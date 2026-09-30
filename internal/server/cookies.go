package server

// cookies.go — cookie сессии (кто вошёл) и flash-сообщений
// (ошибка, которую нужно показать после редиректа).

import (
	"log"
	"net/http"
	"net/url"

	"github.com/ncmapls/PetWeb/internal/storage"
)

const (
	sessionCookie = "petweb_session"
	flashCookie   = "petweb_flash"
)

// startSession создаёт сессию в базе и кладёт её токен в cookie.
//   - HttpOnly — cookie недоступна из JavaScript (защита от кражи через XSS);
//   - SameSite=Lax — браузер не отправит cookie в POST-запросах с чужих
//     сайтов, это базовая защита от CSRF-атак;
//   - Secure — только по HTTPS (включается, если сервер работает через TLS).
func (s *Server) startSession(w http.ResponseWriter, r *http.Request, userID int64) error {
	token, err := s.store.CreateSession(userID)
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		MaxAge:   int(storage.SessionTTL.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil,
	})
	return nil
}

// endSession удаляет сессию из базы и стирает cookie.
func (s *Server) endSession(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		if err := s.store.DeleteSession(c.Value); err != nil {
			log.Printf("выход: %v", err)
		}
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
}

// ---------- Flash-сообщения ----------
// После POST-запроса мы делаем редирект (шаблон Post/Redirect/Get),
// чтобы обновление страницы не отправляло форму повторно. Сообщение
// об ошибке переживает редирект в короткоживущей cookie и удаляется
// сразу после показа.

// setFlash запоминает сообщение для следующей страницы.
func setFlash(w http.ResponseWriter, msg string) {
	http.SetCookie(w, &http.Cookie{Name: flashCookie, Value: url.QueryEscape(msg), Path: "/", MaxAge: 60, HttpOnly: true})
}

// popFlash достаёт сообщение и сразу удаляет cookie, чтобы оно показалось один раз.
func popFlash(w http.ResponseWriter, r *http.Request) string {
	c, err := r.Cookie(flashCookie)
	if err != nil {
		return ""
	}
	http.SetCookie(w, &http.Cookie{Name: flashCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
	msg, _ := url.QueryUnescape(c.Value)
	return msg
}
