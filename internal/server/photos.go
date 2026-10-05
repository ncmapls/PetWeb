package server

// photos.go — загрузка и удаление фотографий профиля.

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/ncmapls/PetWeb/internal/media"
	"github.com/ncmapls/PetWeb/internal/model"
	"github.com/ncmapls/PetWeb/internal/storage"
)

// maxPhotosPerUpload — сколько файлов можно загрузить за один раз.
const maxPhotosPerUpload = 10

// isUserFileError сообщает, виноват ли в ошибке сам файл (не тот формат,
// слишком большой). Такие ошибки показываем человеку, остальные
// (например, нет места на диске) — это ошибка сервера.
func isUserFileError(err error) bool {
	return errors.Is(err, media.ErrBadImage) || errors.Is(err, media.ErrTooLarge)
}

// photosUpload принимает один или несколько файлов из поля "photos"
// и добавляет их в галерею. Плохие файлы пропускаются, а о проблеме
// сообщается flash-сообщением на странице профиля: после POST мы
// делаем редирект, поэтому ошибку передаём через cookie.
func (s *Server) photosUpload(w http.ResponseWriter, r *http.Request, me *model.User) {
	back := "/u/" + me.Tag

	const maxBody = maxPhotosPerUpload*media.MaxImageSize + 1<<20
	if ok, retry := s.allowUpload(r, me, maxBody); !ok {
		setFlash(w, limitMessage("Вы загрузили слишком много файлов за час", retry))
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		msg := "Не удалось загрузить фотографии"
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			msg = fmt.Sprintf("Слишком большой объём: за раз — до %d файлов по 5 МБ", maxPhotosPerUpload)
		}
		setFlash(w, msg)
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	files := r.MultipartForm.File["photos"]
	if len(files) > maxPhotosPerUpload {
		setFlash(w, fmt.Sprintf("За один раз можно загрузить не больше %d фотографий", maxPhotosPerUpload))
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}

	failed := 0
	var lastErr error
	for _, fh := range files {
		name, err := s.images.Save(fh)
		if isUserFileError(err) {
			failed++
			lastErr = err
			continue
		}
		if err != nil {
			s.serverError(w, err)
			return
		}
		if err := s.store.AddPhoto(me.ID, name); err != nil {
			s.images.Remove(name)
			s.serverError(w, err)
			return
		}
	}
	if failed > 0 {
		setFlash(w, fmt.Sprintf("Не загружено файлов: %d. Причина: %v", failed, lastErr))
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

// photoDelete удаляет фотографию. Удалять можно только свои фото:
// для чужих отвечаем 404, чтобы не раскрывать, что такое фото существует.
func (s *Server) photoDelete(w http.ResponseWriter, r *http.Request, me *model.User) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	photo, err := s.store.PhotoByID(id)
	if errors.Is(err, storage.ErrNotFound) || (err == nil && photo.UserID != me.ID) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.serverError(w, err)
		return
	}
	if err := s.store.DeletePhoto(photo.ID); err != nil {
		s.serverError(w, err)
		return
	}
	s.images.Remove(photo.Filename)
	http.Redirect(w, r, "/u/"+me.Tag, http.StatusSeeOther)
}
