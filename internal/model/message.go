package model

// message.go — сообщения и чаты: виды сообщений, строка списка чатов
// и правило, каким сообщением станет присланный файл.

import "time"

// Виды сообщений. От вида зависит, как сообщение выглядит в чате.
const (
	KindText    = "text"    // обычный текст
	KindPhoto   = "photo"   // картинка — показывается прямо в чате
	KindVideo   = "video"   // видеофайл — со встроенным плеером
	KindGIF     = "gif"     // гифка: .gif или беззвучное видео из GIPHY, крутится по кругу
	KindVoice   = "voice"   // голосовое, записанное в браузере
	KindCircle  = "circle"  // видеокружок, записанный с камеры
	KindSticker = "sticker" // стикер — картинка без пузыря (см. sticker.go)
	KindFile    = "file"    // любой другой файл — его скачивают
)

// Message — одно сообщение в чате.
// У текстовых сообщений поля File* пустые, у остальных — описывают файл.
type Message struct {
	ID        int64
	ChatID    int64
	SenderID  int64
	Kind      string // один из Kind*
	Text      string // текст или подпись к фото, видео и файлу
	File      string // имя файла в хранилище (пакет attach)
	FileName  string // исходное имя файла — с ним его и скачают
	FileType  string // MIME-тип, с которым файл отдаётся браузеру
	FileSize  int64  // размер в байтах
	Duration  int    // длительность голосового или кружка, секунды
	Waveform  string // громкость голосового: по цифре 0–9 на столбик
	Sticker   string // стикер: "набор/имя" или "u/<файл>" (см. sticker.go)
	CreatedAt time.Time
}

// Label — название вида сообщения для списка чатов, как в Telegram:
// «Фото», «Голосовое сообщение» или имя файла. У текста названия нет.
func (m *Message) Label() string {
	switch m.Kind {
	case KindPhoto:
		return "Фото"
	case KindVideo:
		return "Видео"
	case KindGIF:
		return "GIF"
	case KindSticker:
		return "Стикер"
	case KindVoice:
		return "Голосовое сообщение"
	case KindCircle:
		return "Видеосообщение"
	case KindFile:
		return m.FileName
	}
	return ""
}

// Snippet — начало текста для списка чатов: первая строка, до 100 символов.
func (m *Message) Snippet() string { return FirstLine(m.Text, 100) }

// Downloadable сообщает, что файл нужно скачивать, а не показывать
// в браузере. Показываем только проверенные форматы фото, видео и звука.
func (m *Message) Downloadable() bool { return m.Kind == KindFile }

// Dialog — строка в списке чатов: с кем переписка, чем она закончилась
// и сколько в ней непрочитанного.
type Dialog struct {
	ChatID   int64
	Peer     *User    // собеседник
	Last     *Message // последнее сообщение чата
	Unread   int      // сколько входящих я ещё не прочитал
	PeerRead int64    // id последнего сообщения, которое прочитал собеседник
}

// LastOut сообщает, что последнее сообщение отправил я, а не собеседник.
func (d *Dialog) LastOut() bool { return d.Last.SenderID != d.Peer.ID }

// LastRead сообщает, что собеседник прочитал последнее сообщение
// (в списке чатов у него две галочки).
func (d *Dialog) LastRead() bool { return d.Last.ID <= d.PeerRead }

// ---------- Какой файл каким сообщением станет ----------

// mediaKinds — форматы обычных вложений, которые браузер умеет показать
// прямо в чате. Всё остальное отправляется как файл для скачивания.
var mediaKinds = map[string]string{
	"image/jpeg":      KindPhoto,
	"image/png":       KindPhoto,
	"image/gif":       KindGIF, // гифка крутится сама, как в Telegram
	"image/webp":      KindPhoto,
	"image/avif":      KindPhoto,
	"video/mp4":       KindVideo,
	"video/webm":      KindVideo,
	"video/quicktime": KindVideo,
}

// voiceTypes — форматы записи с микрофона и тип, с которым её отдавать.
// Браузеры пишут звук по-разному: Chrome — в WebM (по содержимому его
// не отличить от видео), Firefox — в Ogg, Safari — в MP4.
var voiceTypes = map[string]string{
	"video/webm":      "audio/webm",
	"application/ogg": "audio/ogg",
	"video/mp4":       "audio/mp4",
	"audio/mp4":       "audio/mp4",
	"audio/mpeg":      "audio/mpeg",
	"audio/wave":      "audio/wav",
}

// circleTypes — форматы записи с камеры для видеокружков.
var circleTypes = map[string]bool{
	"video/webm": true,
	"video/mp4":  true,
}

// ClassifyFile решает, каким сообщением станет файл.
//   - requested — вид, о котором просит браузер: KindVoice или KindCircle
//     для записей с микрофона и камеры, "" — для обычного вложения;
//   - detected — тип, определённый по содержимому файла.
//
// Возвращает вид сообщения и MIME-тип, с которым файл будет отдаваться.
// Запись неподходящего формата — ошибка, а обычное вложение неизвестного
// формата просто становится файлом для скачивания (application/octet-stream:
// браузер его не откроет, а только сохранит).
func ClassifyFile(requested, detected string) (kind, servedType string, err error) {
	switch requested {
	case KindVoice:
		if t, ok := voiceTypes[detected]; ok {
			return KindVoice, t, nil
		}
		return "", "", ValidationError("Голосовое сообщение: браузер прислал запись в неизвестном формате")
	case KindCircle:
		if circleTypes[detected] {
			return KindCircle, detected, nil
		}
		return "", "", ValidationError("Видеосообщение: браузер прислал запись в неизвестном формате")
	case "":
		if k, ok := mediaKinds[detected]; ok {
			return k, detected, nil
		}
		return KindFile, "application/octet-stream", nil
	}
	return "", "", ValidationError("Неизвестный вид сообщения")
}
