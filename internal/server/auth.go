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

// registerSubmit проверяет логин и пароль, создаёт аккаунт,
// сразу выполняет вход и отправляет на шаг заполнения профиля.
// При ошибке форма показывается снова с сообщением и введённым логином.
func (s *Server) registerSubmit(w http.ResponseWriter, r *http.Request) {
	login := strings.TrimSpace(r.FormValue("login"))
	password := r.FormValue("password")
	data := &view.Page{Form: view.Form{Login: login}}

	if err := model.ValidateCredentials(login, password, r.FormValue("password_confirm")); err != nil {
		data.Error = err.Error()
		s.render(w, r, http.StatusUnprocessableEntity, view.PageRegister, data)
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
		data.Error = "Этот логин уже занят"
		s.render(w, r, http.StatusUnprocessableEntity, view.PageRegister, data)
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
func (s *Server) loginSubmit(w http.ResponseWriter, r *http.Request) {
	login := strings.TrimSpace(r.FormValue("login"))
	password := r.FormValue("password")

	id, hash, err := s.store.CredentialsByLogin(login)
	switch {
	case errors.Is(err, storage.ErrNotFound):
		bcrypt.CompareHashAndPassword(dummyHash, []byte(password)) // выравниваем время ответа
	case err != nil:
		s.serverError(w, err)
		return
	}

	if err != nil || bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		s.render(w, r, http.StatusUnauthorized, view.PageLogin, &view.Page{
			Form:  view.Form{Login: login},
			Error: "Неверный логин или пароль",
		})
		return
	}

	if err := s.startSession(w, r, id); err != nil {
		s.serverError(w, err)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// logout завершает сессию и отправляет на страницу входа.
func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	s.endSession(w, r)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}
