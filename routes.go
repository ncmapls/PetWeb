package main

import (
	"io/fs"
	"log"
	"net/http"
	"strings"
	"time"
)

// routes описывает все URL приложения. Используется встроенный роутер
// net/http (Go 1.22+): он понимает метод в шаблоне ("GET /login")
// и параметры пути ("/u/{nickname}"), которые читаются через r.PathValue.
//
// Обёртки requireAuth / requireProfile пускают на страницу только
// вошедших пользователей (и только с заполненным профилем).
func (a *App) routes() http.Handler {
	mux := http.NewServeMux()

	// Статика вшита в бинарник (см. assets в main.go).
	staticFS, _ := fs.Sub(assets, "static")
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(staticFS)))
	mux.HandleFunc("GET /uploads/", serveUploads)

	// Регистрация и вход — доступны всем.
	mux.HandleFunc("GET /register", a.registerPage)
	mux.HandleFunc("POST /register", a.registerSubmit)
	mux.HandleFunc("GET /login", a.loginPage)
	mux.HandleFunc("POST /login", a.loginSubmit)
	mux.HandleFunc("POST /logout", a.logout)

	// Заполнение профиля после регистрации — нужен только вход.
	mux.HandleFunc("GET /setup", a.requireAuth(a.setupPage))
	mux.HandleFunc("POST /setup", a.requireAuth(a.setupSubmit))

	// Основная часть приложения — нужен вход и заполненный профиль.
	// "{$}" означает «ровно /», иначе маршрут "/" ловил бы все адреса.
	mux.HandleFunc("GET /{$}", a.requireProfile(a.home))
	mux.HandleFunc("GET /settings", a.requireProfile(a.settingsPage))
	mux.HandleFunc("POST /settings", a.requireProfile(a.settingsSubmit))
	mux.HandleFunc("GET /u/{nickname}", a.requireProfile(a.profilePage))
	mux.HandleFunc("POST /photos", a.requireProfile(a.photosUpload))
	mux.HandleFunc("POST /photos/{id}/delete", a.requireProfile(a.photoDelete))
	mux.HandleFunc("GET /api/search", a.requireProfile(a.searchAPI))

	return logRequests(mux)
}

// serveUploads отдаёт загруженные картинки из папки uploads.
// Запросы на саму папку ("/uploads/") отклоняются, чтобы нельзя было
// увидеть список всех файлов. nosniff запрещает браузеру
// «угадывать» тип файла и исполнять картинку как HTML/JS.
func serveUploads(w http.ResponseWriter, r *http.Request) {
	if strings.HasSuffix(r.URL.Path, "/") {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.StripPrefix("/uploads/", http.FileServer(http.Dir(uploadDir))).ServeHTTP(w, r)
}

// logRequests — middleware, который пишет в консоль каждый запрос
// и время его обработки. Удобно при разработке.
func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		if !strings.HasPrefix(r.URL.Path, "/static/") {
			log.Printf("%s %s (%s)", r.Method, r.URL.Path, time.Since(start).Round(time.Millisecond))
		}
	})
}
