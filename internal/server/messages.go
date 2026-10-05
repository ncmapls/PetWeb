package server

// messages.go — отправка сообщений: текст, фото, видео, файлы,
// голосовые и видеокружки, стикеры и GIF (последние два — в stickers.go).

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"strconv"
	"time"

	"github.com/ncmapls/PetWeb/internal/attach"
	"github.com/ncmapls/PetWeb/internal/giphy"
	"github.com/ncmapls/PetWeb/internal/model"
	"github.com/ncmapls/PetWeb/internal/storage"
)

const (
	// maxFilesPerMessage — сколько файлов принимается за один запрос.
	// Наш JS отправляет файлы по одному, а форма без JS — сколько выбрали.
	maxFilesPerMessage = 10
	// maxFieldSize — предел для текстовых полей формы: 4096 символов
	// по 4 байта в худшем случае (эмодзи) — это 16 КБ, берём с запасом.
	maxFieldSize = 64 << 10
	// maxMessageBody — предел всего запроса: файл плюс поля формы.
	maxMessageBody = attach.MaxSize + 1<<20
)

// sentMessage — одно отправленное сообщение в ответе для JS.
type sentMessage struct {
	ID   int64  `json:"id"`
	HTML string `json:"html"` // как оно выглядит у отправителя
}

// sendMessage принимает сообщение (POST /chat/{tag}/messages).
//
// Порядок действий:
//  1. Проверяем ограничения частоты (limits.go): сообщений, новых
//     собеседников и объёма загрузок. Это делается до чтения формы,
//     чтобы не принимать файл, который всё равно не будет отправлен.
//  2. Ограничиваем размер запроса (MaxBytesReader) и читаем форму:
//     файлы сразу сохраняются на диск (readMessageForm).
//  3. Превращаем форму в сообщения и проверяем их. Если что-то не так —
//     удаляем уже сохранённые файлы.
//  4. Находим или создаём чат и сохраняем сообщения в базу.
//  5. Рассылаем их открытым вкладкам обоих собеседников (events.go).
//  6. Отвечаем: JS получает JSON с готовым HTML сообщений, обычная
//     форма — редирект обратно в чат (Post/Redirect/Get).
func (s *Server) sendMessage(w http.ResponseWriter, r *http.Request, me *model.User) {
	peer := s.chatPeer(w, r, me)
	if peer == nil {
		return
	}
	back := "/chat/" + peer.Tag

	// fail сообщает об ошибке: JS получит JSON с текстом, а обычная
	// форма — редирект обратно в чат с flash-сообщением.
	fail := func(status int, msg string) {
		if wantsJSON(r) {
			writeJSON(w, status, errorJSON{msg})
			return
		}
		setFlash(w, msg)
		http.Redirect(w, r, back, http.StatusSeeOther)
	}
	// limited — ответ «слишком часто, подождите».
	limited := func(retry time.Duration, what string) {
		setRetryAfter(w, retry)
		fail(http.StatusTooManyRequests, limitMessage(what, retry))
	}

	if ok, retry := s.limits.messages.Allow(userKey(me), 1); !ok {
		limited(retry, "Вы отправляете сообщения слишком часто")
		return
	}
	// Первое сообщение человеку — это новый чат. Таких можно начать
	// 20 подряд, а дальше 20 в час: так спамер не разошлёт рекламу всем.
	if _, err := s.store.FindChat(me.ID, peer.ID); errors.Is(err, storage.ErrNotFound) {
		if ok, retry := s.limits.newChats.Allow(userKey(me), 1); !ok {
			limited(retry, "Вы начали слишком много новых чатов за час")
			return
		}
	} else if err != nil {
		s.serverError(w, err)
		return
	}
	if ok, retry := s.allowUpload(r, me, maxMessageBody); !ok {
		limited(retry, "Вы загрузили слишком много файлов за час")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxMessageBody)
	form, err := s.readMessageForm(r)
	if err != nil {
		var tooBig *http.MaxBytesError
		var bad model.ValidationError
		switch {
		case errors.As(err, &tooBig), errors.Is(err, attach.ErrTooLarge):
			fail(http.StatusRequestEntityTooLarge, "Файл больше 100 МБ — такой не отправить")
		case errors.As(err, &bad):
			fail(http.StatusUnprocessableEntity, bad.Error())
		default:
			log.Printf("форма сообщения: %v", err)
			fail(http.StatusBadRequest, "Не удалось отправить сообщение")
		}
		return
	}

	msgs, fresh, err := s.buildMessages(r.Context(), me, form)
	if err != nil {
		var bad model.ValidationError
		var busy *giphy.BusyError
		switch {
		case errors.As(err, &bad):
			fail(http.StatusUnprocessableEntity, bad.Error())
		case errors.As(err, &busy):
			limited(busy.Retry, "Запросы к GIPHY на этот час закончились")
		case errors.Is(err, errGiphy):
			log.Printf("GIF: %v", err)
			fail(http.StatusBadGateway, "Не удалось скачать GIF с GIPHY, попробуйте ещё раз")
		default:
			s.serverError(w, err)
		}
		return
	}
	// removeFresh удаляет файлы, сохранённые этим запросом, у сообщений,
	// которые так и не попали в базу. Файл уже отправленной гифки общий
	// с другими сообщениями — его трогать нельзя, поэтому только fresh.
	removeFresh := func(list []*model.Message) {
		for _, m := range list {
			if fresh[m.File] {
				s.files.Remove(m.File)
			}
		}
	}

	chatID, err := s.store.EnsureChat(me.ID, peer.ID)
	if err != nil {
		removeFresh(msgs)
		s.serverError(w, err)
		return
	}

	sent := make([]sentMessage, 0, len(msgs))
	for i, m := range msgs {
		m.ChatID = chatID
		if err := s.store.AddMessage(m); err != nil {
			removeFresh(msgs[i:])
			s.serverError(w, err)
			return
		}
		sent = append(sent, sentMessage{ID: m.ID, HTML: s.publishMessage(chatID, m, me, peer)})
	}

	if wantsJSON(r) {
		writeJSON(w, http.StatusOK, struct {
			Messages []sentMessage `json:"messages"`
		}{sent})
		return
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

// ---------- Разбор формы ----------

// messageForm — разобранная форма отправки сообщения.
type messageForm struct {
	text     string
	kind     string // "" или особый вид: voice, circle, sticker, gif
	duration int    // длительность записи в секундах
	waveform string // «волна» голосового
	sticker  string // какой стикер отправить: "cat/hello" или "u/<файл>"
	giphy    string // id гифки на GIPHY, которую нужно скачать и отправить
	gifFrom  int64  // id сообщения с гифкой, которую отправить ещё раз
	files    []upload
}

// buildMessages превращает форму в сообщения: стикер, гифку или
// обычные (текст, файлы, записи — см. messageForm.messages).
// fresh — файлы, которые сохранил этот запрос: их удалят, если
// сообщение не попадёт в базу. При ошибке такие файлы уже удалены.
func (s *Server) buildMessages(ctx context.Context, me *model.User, form *messageForm) (msgs []*model.Message, fresh map[string]bool, err error) {
	fresh = make(map[string]bool)
	switch form.kind {
	case model.KindSticker, model.KindGIF:
		form.removeFiles(s.files) // файлы с компьютера этим видам не нужны
		var m *model.Message
		if form.kind == model.KindSticker {
			m, err = s.stickerMessage(me, form.sticker)
		} else {
			m, err = s.gifMessage(ctx, me, form, fresh)
		}
		if err != nil {
			return nil, nil, err
		}
		return []*model.Message{m}, fresh, nil
	default:
		msgs, err = form.messages(me.ID)
		if err != nil {
			form.removeFiles(s.files)
			return nil, nil, err
		}
		for _, up := range form.files {
			fresh[up.Name] = true
		}
		return msgs, fresh, nil
	}
}

// upload — файл, уже сохранённый в хранилище, и его исходное имя.
type upload struct {
	*attach.File
	name string
}

// readMessageForm читает multipart-форму по частям, ПОТОКОМ.
//
// Обычный r.ParseMultipartForm сначала складывает большие файлы во
// временную папку, а потом мы копировали бы их к себе — двойная работа
// для видео на 100 МБ. MultipartReader отдаёт части формы по очереди,
// и файл сразу пишется на своё место в хранилище (attach.Save).
// Если что-то пошло не так, уже сохранённые файлы удаляются.
func (s *Server) readMessageForm(r *http.Request) (*messageForm, error) {
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, err
	}
	f := &messageForm{}
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			return f, nil
		}
		if err == nil {
			if part.FormName() == "file" {
				err = f.addFile(s.files, part)
			} else {
				err = f.addField(part)
			}
			part.Close()
		}
		if err != nil {
			f.removeFiles(s.files)
			return nil, err
		}
	}
}

// addFile сохраняет файл из части формы. Пустая часть — это поле
// «файл», в котором ничего не выбрали: её пропускаем.
func (f *messageForm) addFile(files *attach.Store, part *multipart.Part) error {
	if len(f.files) == maxFilesPerMessage {
		return model.ValidationError(fmt.Sprintf("За один раз можно отправить не больше %d файлов", maxFilesPerMessage))
	}
	file, err := files.Save(part)
	if errors.Is(err, attach.ErrEmpty) {
		return nil
	}
	if err != nil {
		return err
	}
	f.files = append(f.files, upload{File: file, name: part.FileName()})
	return nil
}

// addField читает текстовое поле формы (не больше maxFieldSize байт).
func (f *messageForm) addField(part *multipart.Part) error {
	value, err := io.ReadAll(io.LimitReader(part, maxFieldSize))
	if err != nil {
		return err
	}
	switch part.FormName() {
	case "text":
		f.text = string(value)
	case "kind":
		f.kind = string(value)
	case "duration":
		f.duration = model.ParseDuration(string(value))
	case "waveform":
		f.waveform = model.CleanWaveform(string(value))
	case "sticker":
		f.sticker = string(value)
	case "giphy":
		f.giphy = string(value)
	case "gif_from":
		f.gifFrom, _ = strconv.ParseInt(string(value), 10, 64) // не число — 0, «ничего»
	}
	return nil
}

// removeFiles удаляет сохранённые файлы формы (когда сообщение не отправится).
func (f *messageForm) removeFiles(files *attach.Store) {
	for _, up := range f.files {
		files.Remove(up.Name)
	}
}

// messages превращает форму в сообщения:
//   - без файлов — одно текстовое сообщение;
//   - с файлами — по сообщению на файл, а текст становится подписью
//     к последнему (так подпись оказывается под всеми фото, как под
//     альбомом в Telegram). У голосовых и кружков подписей не бывает.
func (f *messageForm) messages(senderID int64) ([]*model.Message, error) {
	text := model.NormalizeText(f.text)
	if err := model.ValidateText(text); err != nil {
		return nil, err
	}
	if len(f.files) == 0 {
		if text == "" {
			return nil, model.ValidationError("Нельзя отправить пустое сообщение")
		}
		return []*model.Message{{SenderID: senderID, Kind: model.KindText, Text: text}}, nil
	}

	msgs := make([]*model.Message, 0, len(f.files))
	for _, up := range f.files {
		kind, fileType, err := model.ClassifyFile(f.kind, up.Type)
		if err != nil {
			return nil, err
		}
		m := &model.Message{
			SenderID: senderID,
			Kind:     kind,
			File:     up.Name,
			FileName: model.CleanFileName(up.name),
			FileType: fileType,
			FileSize: up.Size,
		}
		switch kind {
		case model.KindVoice:
			m.Duration, m.Waveform = f.duration, f.waveform
		case model.KindCircle:
			m.Duration = f.duration
		}
		msgs = append(msgs, m)
	}
	if last := msgs[len(msgs)-1]; last.Kind != model.KindVoice && last.Kind != model.KindCircle {
		last.Text = text
	}
	return msgs, nil
}
