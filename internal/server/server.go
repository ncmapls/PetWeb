// Package server — HTTP-слой PetWeb: маршруты, обработчики страниц,
// middleware и cookie. Сам он ничего не хранит: данные берёт из
// storage (база) и media (картинки), а HTML рисует через view.
//
// Файлы пакета:
//   - routes.go     — список всех адресов сайта;
//   - middleware.go — логирование и проверка входа;
//   - cookies.go    — cookie сессии и flash-сообщений;
//   - auth.go, profile.go, photos.go, search.go — обработчики страниц.
package server

import (
	"io/fs"
	"log"
	"net/http"

	"github.com/ncmapls/PetWeb/internal/media"
	"github.com/ncmapls/PetWeb/internal/storage"
	"github.com/ncmapls/PetWeb/internal/view"
)

// Server объединяет зависимости всех обработчиков. Обработчики —
// методы Server, поэтому получают их через s.store, s.images и т.д.
// без глобальных переменных.
type Server struct {
	store  *storage.Store // база данных
	images *media.Store   // загруженные картинки
	views  *view.Renderer // HTML-шаблоны
	static fs.FS          // CSS и JS
}

// New создаёт сервер из готовых частей (их собирает main.go в корне проекта).
func New(store *storage.Store, images *media.Store, views *view.Renderer, static fs.FS) *Server {
	return &Server{store: store, images: images, views: views, static: static}
}

// render отрисовывает страницу. Если в cookie лежит flash-сообщение
// (см. cookies.go), оно показывается на странице как ошибка.
func (s *Server) render(w http.ResponseWriter, r *http.Request, status int, page string, data *view.Page) {
	if data.Error == "" {
		data.Error = popFlash(w, r)
	}
	if err := s.views.Render(w, status, page, data); err != nil {
		s.serverError(w, err)
	}
}

// serverError пишет подробности в лог, а пользователю показывает
// общее сообщение, не раскрывая внутреннее устройство сервера.
func (s *Server) serverError(w http.ResponseWriter, err error) {
	log.Printf("ошибка сервера: %v", err)
	http.Error(w, "Что-то пошло не так. Попробуйте ещё раз.", http.StatusInternalServerError)
}
