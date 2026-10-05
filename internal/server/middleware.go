package server

// middleware.go — обёртки над обработчиками: логирование запросов
// и проверка, что пользователь вошёл.

import (
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/ncmapls/PetWeb/internal/model"
	"github.com/ncmapls/PetWeb/internal/storage"
)

// logRequests пишет в консоль каждый запрос, код ответа и время
// обработки: "POST /login 429 (0s)". По коду видно, например, что
// сработало ограничение частоты (429). Запросы к статике (CSS/JS)
// не логируются, чтобы не засорять вывод.
func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		if !strings.HasPrefix(r.URL.Path, "/static/") {
			log.Printf("%s %s %d (%s)", r.Method, r.URL.Path, sw.status(), time.Since(start).Round(time.Millisecond))
		}
	})
}

// statusWriter — обёртка над ResponseWriter, которая запоминает
// код ответа. Всё остальное она передаёт настоящему ResponseWriter.
type statusWriter struct {
	http.ResponseWriter
	code int
}

// WriteHeader запоминает код ответа (первый — он и уйдёт клиенту)
// и передаёт его дальше.
func (w *statusWriter) WriteHeader(code int) {
	if w.code == 0 {
		w.code = code
	}
	w.ResponseWriter.WriteHeader(code)
}

// Write пишет тело ответа.
func (w *statusWriter) Write(b []byte) (int, error) {
	if w.code == 0 {
		w.code = http.StatusOK // Write без WriteHeader означает 200
	}
	return w.ResponseWriter.Write(b)
}

// ReadFrom передаёт файл напрямую настоящему ResponseWriter: так
// http.ServeContent (files.go) отдаёт большие файлы без лишнего
// копирования через память, как и без обёртки.
func (w *statusWriter) ReadFrom(r io.Reader) (int64, error) {
	if w.code == 0 {
		w.code = http.StatusOK
	}
	return io.Copy(w.ResponseWriter, r)
}

// Unwrap отдаёт настоящий ResponseWriter. Через него
// http.NewResponseController находит Flush — без этого поток
// событий /events (events.go) не смог бы отправлять данные сразу.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// status — код ответа (200, если обработчик ничего не записал).
func (w *statusWriter) status() int {
	if w.code == 0 {
		return http.StatusOK
	}
	return w.code
}

// authHandler — обработчик, которому уже передан текущий пользователь.
// Так каждой странице не нужно самой читать cookie и ходить в базу.
type authHandler func(w http.ResponseWriter, r *http.Request, me *model.User)

// requireAuth пропускает запрос дальше, только если пользователь вошёл,
// иначе перенаправляет на страницу входа.
func (s *Server) requireAuth(h authHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		me := s.currentUser(r)
		if me == nil {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		h(w, r, me)
	}
}

// requireProfile дополнительно требует заполненный профиль:
// пока нет тега, пользователя всегда возвращает на /setup.
func (s *Server) requireProfile(h authHandler) http.HandlerFunc {
	return s.requireAuth(func(w http.ResponseWriter, r *http.Request, me *model.User) {
		if !me.HasProfile() {
			http.Redirect(w, r, "/setup", http.StatusSeeOther)
			return
		}
		h(w, r, me)
	})
}

// currentUser возвращает вошедшего пользователя по cookie сессии или nil.
// Ошибки базы логируются, а для пользователя это выглядит как «не вошёл».
func (s *Server) currentUser(r *http.Request) *model.User {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return nil
	}
	u, err := s.store.UserBySession(c.Value)
	if err != nil {
		if !errors.Is(err, storage.ErrNotFound) {
			log.Printf("проверка сессии: %v", err)
		}
		return nil
	}
	return u
}
