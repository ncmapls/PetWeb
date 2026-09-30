package server

// middleware.go — обёртки над обработчиками: логирование запросов
// и проверка, что пользователь вошёл.

import (
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/ncmapls/PetWeb/internal/model"
	"github.com/ncmapls/PetWeb/internal/storage"
)

// logRequests пишет в консоль каждый запрос и время его обработки.
// Запросы к статике (CSS/JS) не логируются, чтобы не засорять вывод.
func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		if !strings.HasPrefix(r.URL.Path, "/static/") {
			log.Printf("%s %s (%s)", r.Method, r.URL.Path, time.Since(start).Round(time.Millisecond))
		}
	})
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
// пока нет никнейма, пользователя всегда возвращает на /setup.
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
