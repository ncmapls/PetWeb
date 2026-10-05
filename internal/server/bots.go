package server

// bots.go — проверка «человек ли это» на формах входа и регистрации:
//   - задачка для браузера (proof of work, пакет pow): страница берёт
//     её по адресу /challenge, браузер решает её в фоне, пока человек
//     вводит пароль, и отправляет ответ вместе с формой;
//   - поле-ловушка (honeypot): человек его не видит и не заполняет,
//     а простой бот заполняет все поля подряд и выдаёт себя;
//   - cookie «с этого браузера уже входили»: если бот перебирает пароли
//     к чужому аккаунту, вход в него ограничивается (limits.go), но
//     хозяина, который уже входил с этого браузера, ограничение не трогает.

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ncmapls/PetWeb/internal/pow"
)

const (
	// Формы, которые защищает задачка. Решение для одной не подходит к другой.
	formLogin    = "login"
	formRegister = "register"

	// honeypotField — имя поля-ловушки (см. partials/bot_check.html).
	honeypotField = "website"

	// deviceCookie — cookie «с этого браузера уже входили в аккаунт».
	deviceCookie = "petweb_device"
	deviceTTL    = 365 * 24 * time.Hour
)

// powBits — сложность задачки: сколько нулевых бит нужно в начале хэша.
// В среднем браузеру нужно 2^bits попыток: для входа 2^12 ≈ 4 тысячи
// (мгновенно), для регистрации 2^17 ≈ 130 тысяч (доля секунды на
// компьютере, около секунды на телефоне). Регистрация дороже: боту нужны
// тысячи аккаунтов, а человеку хватает одного.
var powBits = map[string]int{formLogin: 12, formRegister: 17}

// challengeAPI выдаёт новую задачку для формы (GET /challenge?for=login).
// Ответ — JSON {"token", "nonce", "bits"}; его разбирает static/js/pow.js.
func (s *Server) challengeAPI(w http.ResponseWriter, r *http.Request) {
	form := r.URL.Query().Get("for")
	bits, ok := powBits[form]
	if !ok {
		http.Error(w, "нужен параметр for=login или for=register", http.StatusBadRequest)
		return
	}
	w.Header().Set("Cache-Control", "no-store") // каждая задачка одноразовая — не кэшировать
	writeJSON(w, http.StatusOK, s.challenges.Issue(form, bits))
}

// checkHuman проверяет отправленную форму входа или регистрации:
// не заполнена ли ловушка и решена ли задачка. Возвращает текст ошибки
// для человека или "", если всё в порядке.
func (s *Server) checkHuman(r *http.Request, form string) string {
	if r.FormValue(honeypotField) != "" {
		log.Printf("похоже на бота: заполнено поле-ловушка на форме %s (%s)", form, s.clientIP(r))
		return "Не получилось проверить, что вы не робот. Отправьте форму ещё раз."
	}
	err := s.challenges.Verify(r.FormValue("challenge"), r.FormValue("pow"), form)
	switch {
	case err == nil:
		return ""
	case errors.Is(err, pow.ErrMissing):
		return "Не получилось проверить, что вы не робот: для этого нужен JavaScript. Включите его и обновите страницу."
	default:
		// Задачка устарела, уже использована или поддельная. У человека
		// так бывает, если страница была долго открыта или сервер
		// перезапускали: новая страница возьмёт свежую задачку.
		return "Не получилось проверить, что вы не робот. Отправьте форму ещё раз."
	}
}

// ---------- «С этого браузера уже входили» ----------

// rememberDevice запоминает в браузере, что с него вошли в аккаунт userID.
// Значение cookie — id и подпись ключом сервера (HMAC): подделать её
// для чужого аккаунта нельзя. Path=/login — браузер отправляет её только
// на страницу входа, больше она нигде не нужна.
func (s *Server) rememberDevice(w http.ResponseWriter, r *http.Request, userID int64) {
	id := strconv.FormatInt(userID, 10)
	http.SetCookie(w, &http.Cookie{
		Name:     deviceCookie,
		Value:    id + "." + s.deviceSign(id),
		Path:     "/login",
		MaxAge:   int(deviceTTL.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil,
	})
}

// knownDevice сообщает, что с этого браузера уже входили в аккаунт userID.
func (s *Server) knownDevice(r *http.Request, userID int64) bool {
	c, err := r.Cookie(deviceCookie)
	if err != nil {
		return false
	}
	id, sig, ok := strings.Cut(c.Value, ".")
	return ok && id == strconv.FormatInt(userID, 10) && hmac.Equal([]byte(sig), []byte(s.deviceSign(id)))
}

// deviceSign — подпись id пользователя постоянным ключом сервера
// (он хранится в базе, см. storage.Secret).
func (s *Server) deviceSign(id string) string {
	mac := hmac.New(sha256.New, s.deviceKey)
	mac.Write([]byte("device:" + id))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil)[:16])
}

// loginFailKey — в какое ведро считать неудачные попытки входа.
//
// Обычно — в ведро аккаунта (по логину): после 10 ошибок войти в этот
// аккаунт можно не чаще раза в минуту, и перебор паролей становится
// бесполезным. Но тогда бот мог бы «запереть» хозяина, постоянно
// вводя неверные пароли. Поэтому у браузера, с которого в аккаунт уже
// входили, — своё отдельное ведро, и чужие ошибки на него не влияют.
// userID == 0 — такого логина нет; для него тоже считаем ошибки, чтобы
// по ответам нельзя было понять, существует ли логин.
func (s *Server) loginFailKey(r *http.Request, login string, userID int64) string {
	if userID != 0 && s.knownDevice(r, userID) {
		return "device:" + strconv.FormatInt(userID, 10)
	}
	return "login:" + strings.ToLower(login)
}
