package server

// auth.go — регистрация, вход и выход.

import (
	"errors"
	"net/http"
	"strings"

	"golang.org/x/crypto/bcrypt"

	"github.com/ncmapls/PetWeb/internal/model"
	"github.com/ncmapls/PetWeb/internal/storage"
	"github.com/ncmapls/PetWeb/internal/view"
)

// dummyHash — хэш-заглушка. Если логин не найден, мы всё равно проверяем
// пароль против неё: ответ занимает столько же времени, сколько при
// существующем логине, и по времени нельзя узнать, какие логины заняты.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("petweb-dummy"), bcrypt.DefaultCost)

// ---------- Регистрация ----------

// registerPage показывает форму регистрации (вошедших отправляет на главную).
func (s *Server) registerPage(w http.ResponseWriter, r *http.Request) {
	if s.currentUser(r) != nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	s.render(w, r, http.StatusOK, view.PageRegister, &view.Page{})
}

// registerSubmit создаёт аккаунт, сразу выполняет вход и отправляет
// на шаг заполнения профиля.
//
// Порядок проверок — от дешёвых к дорогим:
//  1. Человек ли это: ловушка и задачка для браузера (bots.go).
//  2. Правильные ли логин и пароль.
//  3. Не слишком ли много регистраций с этого адреса (limits.go).
//  4. Только потом — медленный bcrypt и запись в базу.
//
// При ошибке форма показывается снова с сообщением и введённым логином.
func (s *Server) registerSubmit(w http.ResponseWriter, r *http.Request) {
	login := strings.TrimSpace(r.FormValue("login"))
	password := r.FormValue("password")
	data := &view.Page{Form: view.Form{Login: login}}
	fail := func(status int, msg string) {
		data.Error = msg
		s.render(w, r, status, view.PageRegister, data)
	}

	if msg := s.checkHuman(r, formRegister); msg != "" {
		fail(http.StatusBadRequest, msg)
		return
	}
	if err := model.ValidateCredentials(login, password, r.FormValue("password_confirm")); err != nil {
		fail(http.StatusUnprocessableEntity, err.Error())
		return
	}
	if ok, retry := s.limits.register.Allow(s.clientIP(r), 1); !ok {
		setRetryAfter(w, retry)
		fail(http.StatusTooManyRequests, limitMessage("Слишком много регистраций с вашего адреса", retry))
		return
	}

	// bcrypt сам добавляет соль и намеренно работает медленно,
	// чтобы подбор паролей по украденной базе был очень дорогим.
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		s.serverError(w, err)
		return
	}
	id, err := s.store.CreateUser(login, string(hash))
	if errors.Is(err, storage.ErrDuplicate) {
		fail(http.StatusUnprocessableEntity, "Этот логин уже занят")
		return
	}
	if err != nil {
		s.serverError(w, err)
		return
	}

	if err := s.startSession(w, r, id); err != nil {
		s.serverError(w, err)
		return
	}
	s.rememberDevice(w, r, id)
	http.Redirect(w, r, "/setup", http.StatusSeeOther)
}

// ---------- Вход и выход ----------

// loginPage показывает форму входа.
func (s *Server) loginPage(w http.ResponseWriter, r *http.Request) {
	if s.currentUser(r) != nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	s.render(w, r, http.StatusOK, view.PageLogin, &view.Page{})
}

// loginSubmit сверяет пароль с хэшем из базы и при успехе создаёт сессию.
// Сообщение об ошибке одинаковое для «нет логина» и «неверный пароль»,
// чтобы не подсказывать, какие логины существуют.
//
// Защита от перебора паролей:
//  1. Человек ли это: ловушка и задачка для браузера (bots.go).
//  2. С одного адреса — не больше 10 попыток в минуту.
//  3. В один аккаунт — после 10 ошибок не чаще попытки в минуту
//     (кроме браузера, с которого в него уже входили, см. loginFailKey).
//
// Обе проверки частоты идут до bcrypt: он медленный, и без них поток
// попыток входа загрузил бы процессор сервера.
func (s *Server) loginSubmit(w http.ResponseWriter, r *http.Request) {
	login := strings.TrimSpace(r.FormValue("login"))
	password := r.FormValue("password")
	fail := func(status int, msg string) {
		s.render(w, r, status, view.PageLogin, &view.Page{Form: view.Form{Login: login}, Error: msg})
	}

	if msg := s.checkHuman(r, formLogin); msg != "" {
		fail(http.StatusBadRequest, msg)
		return
	}
	if ok, retry := s.limits.login.Allow(s.clientIP(r), 1); !ok {
		setRetryAfter(w, retry)
		fail(http.StatusTooManyRequests, limitMessage("Слишком много попыток входа", retry))
		return
	}

	id, hash, err := s.store.CredentialsByLogin(login)
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		s.serverError(w, err)
		return
	}
	failKey := s.loginFailKey(r, login, id)
	if retry := s.limits.loginFail.Wait(failKey); retry > 0 {
		setRetryAfter(w, retry)
		fail(http.StatusTooManyRequests, limitMessage("Слишком много неудачных попыток входа в этот аккаунт", retry))
		return
	}

	if err != nil { // логина нет
		bcrypt.CompareHashAndPassword(dummyHash, []byte(password)) // выравниваем время ответа
	}
	if err != nil || bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		s.limits.loginFail.Allow(failKey, 1) // считаем ошибку
		fail(http.StatusUnauthorized, "Неверный логин или пароль")
		return
	}

	if err := s.startSession(w, r, id); err != nil {
		s.serverError(w, err)
		return
	}
	s.limits.loginFail.Reset(failKey) // вошёл — прошлые ошибки больше не считаются
	s.rememberDevice(w, r, id)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// logout завершает сессию и отправляет на страницу входа.
func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	s.endSession(w, r)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}
