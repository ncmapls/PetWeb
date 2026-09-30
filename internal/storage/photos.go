package storage

// photos.go — записи о фотографиях профиля. Сами файлы хранит пакет media,
// а здесь только «кто что загрузил».

import "github.com/ncmapls/PetWeb/internal/model"

// AddPhoto добавляет запись о загруженной фотографии.
func (s *Store) AddPhoto(userID int64, filename string) error {
	_, err := s.db.Exec(`INSERT INTO photos (user_id, filename) VALUES (?, ?)`, userID, filename)
	return err
}

// PhotosByUser возвращает фотографии пользователя, новые — первыми.
func (s *Store) PhotosByUser(userID int64) ([]model.Photo, error) {
	rows, err := s.db.Query(`SELECT id, user_id, filename FROM photos WHERE user_id = ? ORDER BY id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var photos []model.Photo
	for rows.Next() {
		var p model.Photo
		if err := rows.Scan(&p.ID, &p.UserID, &p.Filename); err != nil {
			return nil, err
		}
		photos = append(photos, p)
	}
	return photos, rows.Err()
}

// PhotoByID нужен при удалении: чтобы проверить владельца и узнать имя файла.
// Нет такого фото — ErrNotFound.
func (s *Store) PhotoByID(id int64) (*model.Photo, error) {
	p := &model.Photo{}
	err := s.db.QueryRow(`SELECT id, user_id, filename FROM photos WHERE id = ?`, id).Scan(&p.ID, &p.UserID, &p.Filename)
	if err != nil {
		return nil, notFound(err)
	}
	return p, nil
}

// DeletePhoto удаляет запись о фотографии (файл удаляет вызывающий код).
func (s *Store) DeletePhoto(id int64) error {
	_, err := s.db.Exec(`DELETE FROM photos WHERE id = ?`, id)
	return err
}
