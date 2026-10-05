package server

// routes.go — карта сайта: какой адрес какой обработчик вызывает.

import (
	"io/fs"
	"mime"
	"net/http"

	"github.com/ncmapls/PetWeb/internal/media"
)

// Handler возвращает корневой обработчик со всеми маршрутами.
//
// Используется встроенный роутер net/http (Go 1.22+): он понимает метод
// в шаблоне ("GET /login") и параметры пути ("/u/{tag}"), которые
// читаются через r.PathValue. Обёртки requireAuth / requireProfile
// (middleware.go) пускают только вошедших пользователей и только
// с заполненным профилем.
//
// Все запросы проходят через две общие обёртки: logRequests пишет их
// в лог, а limitRequests (limits.go) не даёт одному IP завалить сервер.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Файлы: статика вшита в бинарник, картинки лежат на диске.
	mux.Handle("GET /static/", staticHandler(s.static))
	mux.Handle("GET "+media.URLPrefix, s.images.Handler())

	// Регистрация и вход — доступны всем. Задачку для защиты этих
	// форм от ботов браузер берёт по адресу /challenge (bots.go).
	mux.HandleFunc("GET /register", s.registerPage)
	mux.HandleFunc("POST /register", s.registerSubmit)
	mux.HandleFunc("GET /login", s.loginPage)
	mux.HandleFunc("POST /login", s.loginSubmit)
	mux.HandleFunc("POST /logout", s.logout)
	mux.HandleFunc("GET /challenge", s.challengeAPI)

	// Заполнение профиля после регистрации — нужен только вход.
	mux.HandleFunc("GET /setup", s.requireAuth(s.setupPage))
	mux.HandleFunc("POST /setup", s.requireAuth(s.setupSubmit))

	// Основная часть приложения — нужен вход и заполненный профиль.
	// "{$}" означает «ровно /», иначе маршрут "/" ловил бы все адреса.
	mux.HandleFunc("GET /{$}", s.requireProfile(s.home))
	mux.HandleFunc("GET /settings", s.requireProfile(s.settingsPage))
	mux.HandleFunc("POST /settings", s.requireProfile(s.settingsSubmit))
	mux.HandleFunc("GET /u/{tag}", s.requireProfile(s.profilePage))
	mux.HandleFunc("POST /photos", s.requireProfile(s.photosUpload))
	mux.HandleFunc("POST /photos/{id}/delete", s.requireProfile(s.photoDelete))
	mux.HandleFunc("GET /api/search", s.requireProfile(s.searchAPI))

	// Чаты: страница, история, отправка, отметка «прочитано» и файлы.
	mux.HandleFunc("GET /chat/{tag}", s.requireProfile(s.chatPage))
	mux.HandleFunc("GET /chat/{tag}/messages", s.requireProfile(s.chatMessages))
	mux.HandleFunc("POST /chat/{tag}/messages", s.requireProfile(s.sendMessage))
	mux.HandleFunc("POST /chat/{tag}/read", s.requireProfile(s.chatRead))
	mux.HandleFunc("GET /files/{id}", s.requireProfile(s.chatFile))
	mux.HandleFunc("GET /api/chats", s.requireProfile(s.dialogsAPI))
	// Стикеры и GIF: панель в поле ввода, свои стикеры, поиск GIF (stickers.go).
	mux.HandleFunc("GET /api/picker", s.requireProfile(s.pickerAPI))
	mux.HandleFunc("GET /api/gifs", s.requireProfile(s.gifsAPI))
	mux.HandleFunc("POST /stickers", s.requireProfile(s.stickerUpload))
	mux.HandleFunc("POST /stickers/save", s.requireProfile(s.stickerSave))
	mux.HandleFunc("POST /stickers/{id}/delete", s.requireProfile(s.stickerDelete))
	// Поток событий: новые сообщения и отметки о прочтении (events.go).
	mux.HandleFunc("GET /events", s.requireProfile(s.events))

	return logRequests(s.limitRequests(mux))
}

// staticHandler отдаёт CSS и JS по адресу /static/.
func staticHandler(files fs.FS) http.Handler {
	// На Windows Go берёт MIME-типы файлов из реестра, а там .js бывает
	// записан как text/plain. Браузер тогда откажется запускать
	// JS-модули (<script type="module">), поэтому задаём типы явно.
	mime.AddExtensionType(".js", "text/javascript; charset=utf-8")
	mime.AddExtensionType(".css", "text/css; charset=utf-8")
	return http.StripPrefix("/static/", http.FileServerFS(files))
}
