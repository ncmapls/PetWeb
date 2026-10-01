package server

// files.go — отдача файлов из сообщений: фото, видео, голосовых,
// кружков и документов.

import (
	"errors"
	"io/fs"
	"mime"
	"net/http"
	"strconv"

	"github.com/ncmapls/PetWeb/internal/model"
	"github.com/ncmapls/PetWeb/internal/storage"
)

// chatFile отдаёт файл сообщения (GET /files/{id}, где id — id сообщения).
//
// Файл получает только участник чата. Всем остальным отвечаем 404, как
// будто файла нет: так нельзя даже узнать, существует ли сообщение.
//
// Заголовки ответа:
//   - Content-Type — тип, который мы сами определили при загрузке;
//   - X-Content-Type-Options: nosniff — браузер не будет «угадывать»
//     тип и не выполнит файл как HTML или JS;
//   - Content-Security-Policy: sandbox — даже если файл откроют как
//     страницу, скрипты в нём не запустятся;
//   - Content-Disposition — показать в браузере (inline) или скачать
//     (attachment) под исходным именем. Документы всегда скачиваются.
//
// http.ServeContent умеет отдавать файл по частям (Range-запросы):
// без этого в видео и голосовых нельзя перематывать, а Safari вообще
// отказывается их проигрывать.
func (s *Server) chatFile(w http.ResponseWriter, r *http.Request, me *model.User) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	m, err := s.store.MessageByID(id)
	if errors.Is(err, storage.ErrNotFound) || (err == nil && m.File == "") {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.serverError(w, err)
		return
	}
	member, err := s.store.IsMember(m.ChatID, me.ID)
	if err != nil {
		s.serverError(w, err)
		return
	}
	if !member {
		http.NotFound(w, r)
		return
	}

	f, err := s.files.Open(m.File)
	if errors.Is(err, fs.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.serverError(w, err)
		return
	}
	defer f.Close()

	disposition := "inline"
	if m.Downloadable() {
		disposition = "attachment"
	}
	// FormatMediaType сам закодирует русские буквы и кавычки в имени файла.
	cd := mime.FormatMediaType(disposition, map[string]string{"filename": m.FileName})
	if cd == "" {
		cd = disposition
	}

	h := w.Header()
	h.Set("Content-Type", m.FileType)
	h.Set("Content-Disposition", cd)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "sandbox")
	// Файл сообщения никогда не меняется — браузер может хранить его
	// у себя сколько угодно (private — только в своём кэше, не в общих).
	h.Set("Cache-Control", "private, max-age=31536000, immutable")
	http.ServeContent(w, r, "", m.CreatedAt, f)
}
