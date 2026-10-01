package storage

// chats.go — чаты и их участники: личный чат двух людей, список чатов
// для левой панели и отметки о прочтении.

import (
	"errors"
	"strconv"

	"github.com/ncmapls/PetWeb/internal/model"
)

// pairKey — ключ личного чата: "меньший_id:больший_id". Чат Алисы
// с Бобом и чат Боба с Алисой — один и тот же, поэтому id сортируются.
func pairKey(a, b int64) string {
	if a > b {
		a, b = b, a
	}
	return strconv.FormatInt(a, 10) + ":" + strconv.FormatInt(b, 10)
}

// FindChat возвращает id личного чата пользователей a и b.
// Если они ещё не переписывались — ErrNotFound.
func (s *Store) FindChat(a, b int64) (int64, error) {
	var id int64
	err := s.db.QueryRow(`SELECT id FROM chats WHERE pair = ?`, pairKey(a, b)).Scan(&id)
	return id, notFound(err)
}

// EnsureChat возвращает id личного чата a и b, при необходимости создавая
// его. Чат создаётся при первом сообщении, а не при открытии страницы,
// поэтому пустых чатов в списке не бывает.
//
// Обычно чат уже есть — тогда хватает одного быстрого SELECT. Иначе чат
// создаётся в транзакции: либо появятся и чат, и оба участника, либо
// ничего. INSERT OR IGNORE вместе с UNIQUE(pair) защищает от гонки:
// если двое одновременно напишут друг другу, чат всё равно будет один.
func (s *Store) EnsureChat(a, b int64) (int64, error) {
	if id, err := s.FindChat(a, b); !errors.Is(err, ErrNotFound) {
		return id, err // нашли (или настоящая ошибка базы)
	}

	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() // после успешного Commit ничего не делает

	key := pairKey(a, b)
	if _, err := tx.Exec(`INSERT OR IGNORE INTO chats (pair) VALUES (?)`, key); err != nil {
		return 0, err
	}
	var id int64
	if err := tx.QueryRow(`SELECT id FROM chats WHERE pair = ?`, key).Scan(&id); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(`INSERT OR IGNORE INTO chat_members (chat_id, user_id) VALUES (?, ?), (?, ?)`, id, a, id, b); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

// IsMember сообщает, состоит ли пользователь в чате. По этому правилу
// решается, можно ли ему скачать файл из сообщения.
func (s *Store) IsMember(chatID, userID int64) (bool, error) {
	var ok bool
	err := s.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM chat_members WHERE chat_id = ? AND user_id = ?)`, chatID, userID).Scan(&ok)
	return ok, err
}

// MarkRead отмечает, что пользователь прочитал сообщения чата до upTo
// включительно. Отметка только растёт, и «прочитать наперёд» — дальше
// последнего сообщения чата — нельзя. changed сообщает, сдвинулась ли
// отметка: если нет (всё уже было прочитано), сообщать об этом некому.
func (s *Store) MarkRead(chatID, userID, upTo int64) (changed bool, err error) {
	res, err := s.db.Exec(`
		UPDATE chat_members SET last_read = ?
		WHERE chat_id = ? AND user_id = ? AND last_read < ?
		  AND ? <= (SELECT COALESCE(MAX(id), 0) FROM messages WHERE chat_id = ?)`,
		upTo, chatID, userID, upTo, upTo, chatID,
	)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// LastRead возвращает id последнего сообщения, прочитанного пользователем.
func (s *Store) LastRead(chatID, userID int64) (int64, error) {
	var id int64
	err := s.db.QueryRow(`SELECT last_read FROM chat_members WHERE chat_id = ? AND user_id = ?`, chatID, userID).Scan(&id)
	return id, notFound(err)
}

// dialogQuery — общая часть запросов списка чатов. Для каждого чата
// пользователя (me — его строка в chat_members) выбирает собеседника
// (peer и u), последнее сообщение (m) и число непрочитанных входящих:
// сообщений новее отметки me.last_read, отправленных не им.
// Чаты без сообщений в список не попадают — их отбрасывает JOIN с messages.
const dialogQuery = `
	SELECT me.chat_id, peer.last_read,
		(SELECT COUNT(*) FROM messages x
		 WHERE x.chat_id = me.chat_id AND x.id > me.last_read AND x.sender_id <> me.user_id),
		` + userColumns + `, ` + messageColumns + `
	FROM chat_members me
	JOIN chat_members peer ON peer.chat_id = me.chat_id AND peer.user_id <> me.user_id
	JOIN users u ON u.id = peer.user_id
	JOIN messages m ON m.id = (SELECT MAX(id) FROM messages WHERE chat_id = me.chat_id)
	WHERE me.user_id = ?`

// scanDialog читает одну строку dialogQuery.
func scanDialog(r rowScanner) (*model.Dialog, error) {
	d := &model.Dialog{Peer: &model.User{}, Last: &model.Message{}}
	dest := append([]any{&d.ChatID, &d.PeerRead, &d.Unread}, userFields(d.Peer)...)
	dest = append(dest, messageFields(d.Last)...)
	if err := r.Scan(dest...); err != nil {
		return nil, notFound(err)
	}
	return d, nil
}

// Dialogs возвращает чаты пользователя для левой панели: сверху те,
// где последнее сообщение самое свежее, — как в Telegram.
func (s *Store) Dialogs(userID int64) ([]*model.Dialog, error) {
	rows, err := s.db.Query(dialogQuery+` ORDER BY m.id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var dialogs []*model.Dialog
	for rows.Next() {
		d, err := scanDialog(rows)
		if err != nil {
			return nil, err
		}
		dialogs = append(dialogs, d)
	}
	return dialogs, rows.Err()
}

// Dialog возвращает одну строку списка чатов — её сервер рассылает
// открытым вкладкам, когда в чате что-то меняется.
func (s *Store) Dialog(chatID, userID int64) (*model.Dialog, error) {
	return scanDialog(s.db.QueryRow(dialogQuery+` AND me.chat_id = ?`, userID, chatID))
}
