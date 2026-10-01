// Package server — HTTP-слой PetWeb: маршруты, обработчики страниц,
// middleware и cookie. Сам он ничего не хранит: данные берёт из
// storage (база), media (картинки профилей и стикеры), attach (файлы
// из чатов) и giphy (поиск GIF), а HTML рисует через view.
//
// Файлы пакета:
//   - routes.go     — список всех адресов сайта;
//   - middleware.go — логирование и проверка входа;
//   - cookies.go    — cookie сессии и flash-сообщений;
//   - auth.go, profile.go, photos.go, search.go — обработчики страниц;
//   - chats.go, messages.go, files.go — чаты, отправка сообщений, файлы;
//   - stickers.go   — стикеры и GIF: панель в поле ввода, свои стикеры;
//   - events.go     — «живые» обновления: поток событий для вкладок.
package server

import (
	"encoding/json"
	"io/fs"
	"log"
	"net/http"
	"strings"

	"github.com/ncmapls/PetWeb/internal/attach"
	"github.com/ncmapls/PetWeb/internal/giphy"
	"github.com/ncmapls/PetWeb/internal/hub"
	"github.com/ncmapls/PetWeb/internal/media"
	"github.com/ncmapls/PetWeb/internal/model"
	"github.com/ncmapls/PetWeb/internal/storage"
	"github.com/ncmapls/PetWeb/internal/view"
)

// Server объединяет зависимости всех обработчиков. Обработчики —
// методы Server, поэтому получают их через s.store, s.images и т.д.
// без глобальных переменных.
type Server struct {
	store  *storage.Store // база данных
	images *media.Store   // картинки профилей
	files  *attach.Store  // файлы из чатов
	gifs   *giphy.Client  // поиск GIF через GIPHY
	views  *view.Renderer // HTML-шаблоны
	static fs.FS          // CSS и JS
	hub    *hub.Hub       // рассылка событий открытым вкладкам
}

// New создаёт сервер из готовых частей (их собирает main.go в корне проекта).
func New(store *storage.Store, images *media.Store, files *attach.Store, gifs *giphy.Client, views *view.Renderer, static fs.FS) *Server {
	return &Server{store: store, images: images, files: files, gifs: gifs, views: views, static: static, hub: hub.New()}
}

// Close просит завершиться все открытые потоки событий (/events).
// main.go вызывает его при остановке сервера: иначе Shutdown ждал бы
// эти «вечные» соединения до конца отведённого времени.
func (s *Server) Close() { s.hub.Close() }

// render отрисовывает страницу. Если в cookie лежит flash-сообщение
// (см. cookies.go), оно показывается на странице как ошибка.
//
// Для страниц после входа render ещё и загружает список чатов: он виден
// в левой панели на любой странице интерфейса. Если загрузить его
// не удалось, страница всё равно показывается — просто без списка.
func (s *Server) render(w http.ResponseWriter, r *http.Request, status int, page string, data *view.Page) {
	if data.Error == "" {
		data.Error = popFlash(w, r)
	}
	if data.Me != nil && data.Me.HasProfile() && data.Dialogs == nil {
		dialogs, err := s.store.Dialogs(data.Me.ID)
		if err != nil {
			log.Printf("список чатов: %v", err)
		}
		data.Dialogs = view.NewDialogs(dialogs, peerID(data.Peer))
	}
	if err := s.views.Render(w, status, page, data); err != nil {
		s.serverError(w, err)
	}
}

// peerID — id собеседника в открытом чате или 0, если чат не открыт.
func peerID(peer *model.User) int64 {
	if peer == nil {
		return 0
	}
	return peer.ID
}

// serverError пишет подробности в лог, а пользователю показывает
// общее сообщение, не раскрывая внутреннее устройство сервера.
func (s *Server) serverError(w http.ResponseWriter, err error) {
	log.Printf("ошибка сервера: %v", err)
	http.Error(w, "Что-то пошло не так. Попробуйте ещё раз.", http.StatusInternalServerError)
}

// ---------- Ответы для JavaScript ----------

// wantsJSON сообщает, что запрос отправил наш JS (fetch или XHR
// с заголовком Accept: application/json), а не обычная HTML-форма.
// От этого зависит, отвечать JSON-ом или редиректом на страницу.
func wantsJSON(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept"), "application/json")
}

// writeJSON отвечает JSON-ом с нужным HTTP-статусом.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v) // ошибка здесь — обрыв связи, исправить её уже нельзя
}

// errorJSON — ответ с ошибкой для JS: {"error": "текст для человека"}.
type errorJSON struct {
	Error string `json:"error"`
}
