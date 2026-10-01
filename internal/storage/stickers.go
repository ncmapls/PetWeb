package storage

// stickers.go — свои стикеры пользователей. Картинки хранит пакет media
// (как аватары), а здесь только записи «чей это стикер».

import "github.com/ncmapls/PetWeb/internal/model"

// AddSticker добавляет картинку в набор пользователя и возвращает стикер.
// INSERT OR IGNORE: если картинка уже в наборе, второй раз она не добавится
// (не даст UNIQUE), а вернётся существующий стикер.
func (s *Store) AddSticker(userID int64, file string) (*model.Sticker, error) {
	if _, err := s.db.Exec(`INSERT OR IGNORE INTO stickers (user_id, file) VALUES (?, ?)`, userID, file); err != nil {
		return nil, err
	}
	st := &model.Sticker{UserID: userID, File: file}
	err := s.db.QueryRow(`SELECT id FROM stickers WHERE user_id = ? AND file = ?`, userID, file).Scan(&st.ID)
	if err != nil {
		return nil, err
	}
	return st, nil
}

// Stickers возвращает набор пользователя, новые стикеры — первыми.
func (s *Store) Stickers(userID int64) ([]model.Sticker, error) {
	rows, err := s.db.Query(`SELECT id, user_id, file FROM stickers WHERE user_id = ? ORDER BY id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var stickers []model.Sticker
	for rows.Next() {
		var st model.Sticker
		if err := rows.Scan(&st.ID, &st.UserID, &st.File); err != nil {
			return nil, err
		}
		stickers = append(stickers, st)
	}
	return stickers, rows.Err()
}

// DeleteSticker убирает стикер из набора пользователя. Саму картинку
// не удаляем: стикер могли уже отправить в чат, и там он должен остаться.
// deleted=false — такого стикера у пользователя нет.
func (s *Store) DeleteSticker(userID, id int64) (deleted bool, err error) {
	res, err := s.db.Exec(`DELETE FROM stickers WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// HasSticker сообщает, есть ли картинка в наборе пользователя.
// Отправить свой стикер можно только из своего набора.
func (s *Store) HasSticker(userID int64, file string) (bool, error) {
	var ok bool
	err := s.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM stickers WHERE user_id = ? AND file = ?)`, userID, file).Scan(&ok)
	return ok, err
}

// IsStickerFile сообщает, что картинка — чей-то стикер: она есть в чьём-то
// наборе или её уже отправляли стикером. Только такую картинку можно
// сохранить к себе из чата.
func (s *Store) IsStickerFile(file string) (bool, error) {
	var ok bool
	err := s.db.QueryRow(`
		SELECT EXISTS (SELECT 1 FROM stickers WHERE file = ?)
		    OR EXISTS (SELECT 1 FROM messages WHERE kind = ? AND sticker = ?)`,
		file, model.KindSticker, model.Sticker{File: file}.Ref(),
	).Scan(&ok)
	return ok, err
}
