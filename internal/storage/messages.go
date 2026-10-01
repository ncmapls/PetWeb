package storage

// messages.go — сообщения: сохранение и история чата. Сами файлы
// из сообщений хранит пакет attach, а здесь только сведения о них.

import (
	"math"
	"slices"
	"time"

	"github.com/ncmapls/PetWeb/internal/model"
)

// messageColumns — колонки сообщения. Таблица messages везде
// используется под псевдонимом "m".
const messageColumns = "m.id, m.chat_id, m.sender_id, m.kind, m.body, m.file, m.file_name," +
	" m.file_type, m.file_size, m.duration, m.waveform, m.sticker, m.created_at"

// messageFields — куда читать колонки messageColumns (порядок важен!).
func messageFields(m *model.Message) []any {
	return []any{&m.ID, &m.ChatID, &m.SenderID, &m.Kind, &m.Text, &m.File, &m.FileName,
		&m.FileType, &m.FileSize, &m.Duration, &m.Waveform, &m.Sticker, unixTime{&m.CreatedAt}}
}

// AddMessage сохраняет сообщение и заполняет его ID и CreatedAt.
func (s *Store) AddMessage(m *model.Message) error {
	// Время храним с точностью до секунды — так же его и прочитаем потом.
	m.CreatedAt = time.Unix(time.Now().Unix(), 0)
	res, err := s.db.Exec(`
		INSERT INTO messages (chat_id, sender_id, kind, body, file, file_name,
			file_type, file_size, duration, waveform, sticker, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ChatID, m.SenderID, m.Kind, m.Text, m.File, m.FileName,
		m.FileType, m.FileSize, m.Duration, m.Waveform, m.Sticker, m.CreatedAt.Unix(),
	)
	if err != nil {
		return err
	}
	m.ID, err = res.LastInsertId()
	return err
}

// MessageByID возвращает одно сообщение (нужно, чтобы отдать файл
// и проверить, из какого оно чата). Нет такого — ErrNotFound.
func (s *Store) MessageByID(id int64) (*model.Message, error) {
	m := &model.Message{}
	err := s.db.QueryRow(`SELECT `+messageColumns+` FROM messages m WHERE m.id = ?`, id).Scan(messageFields(m)...)
	if err != nil {
		return nil, notFound(err)
	}
	return m, nil
}

// Messages возвращает страницу истории чата: до limit сообщений старше
// beforeID (0 — самые новые), от старых к новым — в том порядке,
// в котором они идут в чате. more сообщает, что есть сообщения ещё старше.
//
// Как это работает: берём limit+1 сообщение от новых к старым. Если
// нашлось больше limit, значит, история не кончилась — лишнее
// отбрасываем, а список переворачиваем.
func (s *Store) Messages(chatID, beforeID int64, limit int) (msgs []*model.Message, more bool, err error) {
	if beforeID <= 0 {
		beforeID = math.MaxInt64
	}
	msgs, err = s.queryMessages(`
		SELECT `+messageColumns+` FROM messages m
		WHERE m.chat_id = ? AND m.id < ?
		ORDER BY m.id DESC LIMIT ?`,
		chatID, beforeID, limit+1,
	)
	if err != nil {
		return nil, false, err
	}
	if len(msgs) > limit {
		msgs, more = msgs[:limit], true
	}
	slices.Reverse(msgs)
	return msgs, more, nil
}

// MessagesAfter возвращает до limit сообщений новее afterID, от старых
// к новым. Нужен вкладке, которая потеряла связь: она догружает всё,
// что пришло, пока её не было. more — пропущено больше, чем limit.
func (s *Store) MessagesAfter(chatID, afterID int64, limit int) (msgs []*model.Message, more bool, err error) {
	msgs, err = s.queryMessages(`
		SELECT `+messageColumns+` FROM messages m
		WHERE m.chat_id = ? AND m.id > ?
		ORDER BY m.id LIMIT ?`,
		chatID, afterID, limit+1,
	)
	if err != nil {
		return nil, false, err
	}
	if len(msgs) > limit {
		msgs, more = msgs[:limit], true
	}
	return msgs, more, nil
}

// queryMessages выполняет запрос, который возвращает колонки messageColumns.
func (s *Store) queryMessages(query string, args ...any) ([]*model.Message, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var msgs []*model.Message
	for rows.Next() {
		m := &model.Message{}
		if err := rows.Scan(messageFields(m)...); err != nil {
			return nil, err
		}
		msgs = append(msgs, m)
	}
	return msgs, rows.Err()
}

// ---------- GIF ----------

// RecentGifs возвращает гифки, которые пользователь недавно отправлял, —
// для вкладки «Недавние» в панели GIF. Без повторов: если одну гифку
// отправляли несколько раз, берётся последнее сообщение с ней.
func (s *Store) RecentGifs(userID int64, limit int) ([]*model.Message, error) {
	return s.queryMessages(`
		SELECT `+messageColumns+` FROM messages m
		WHERE m.id IN (
			SELECT MAX(id) FROM messages
			WHERE kind = ? AND sender_id = ?
			GROUP BY file
		)
		ORDER BY m.id DESC LIMIT ?`,
		model.KindGIF, userID, limit,
	)
}

// GifByFileName ищет уже скачанную гифку по имени файла (например,
// "giphy-<id>"), чтобы не качать одну и ту же гифку с GIPHY повторно.
// Нет такой — ErrNotFound.
func (s *Store) GifByFileName(name string) (*model.Message, error) {
	m := &model.Message{}
	err := s.db.QueryRow(`
		SELECT `+messageColumns+` FROM messages m
		WHERE m.kind = ? AND m.file_name = ?
		ORDER BY m.id DESC LIMIT 1`,
		model.KindGIF, name,
	).Scan(messageFields(m)...)
	if err != nil {
		return nil, notFound(err)
	}
	return m, nil
}
