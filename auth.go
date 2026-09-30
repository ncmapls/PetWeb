package main

// auth.go — регистрация, вход, выход, cookie сессии и middleware,
// которое пускает на закрытые страницы только вошедших пользователей.

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"log"
	"net/http"
	"regexp"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

const sessionCookie = "petweb_session"

// loginRe — допустимый логин: 3–32 символа, латиница, цифры, "_", "." и "-".
var loginRe = regexp.MustCompile(`^[a-zA-Z0-9_.-]{3,32}$`)

// dummyHash — хэш-заглушка. Если логин не найден, мы всё равно проверяем
// пароль против неё: ответ занимает столько же времени, сколько при
// существующем логине, и по времени нельзя узнать, какие логины заняты.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("petweb-dummy"), bcrypt.DefaultCost)

// randomHex возвращает n криптостойких случайных байт в виде hex-строки.
// Используется для токенов сессий и имён загруженных файлов.
func randomHex(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// ---------- Регистрация ----------

// registerPage показывает форму регистрации (вошедших отправляет на главную).
func (a *App) registerPage(w http.ResponseWriter, r *http.Request) {
	if a.currentUser(r) != nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	a.render(w, r, http.StatusOK, "register.html", &PageData{})
}

// registerSubmit проверяет логин и пароль, создаёт аккаунт,
// сразу выполняет вход и отправляет на шаг заполнения профиля.
// При ошибке форма показывается снова с сообщением и введённым логином.
func (a *App) registerSubmit(w http.ResponseWriter, r *http.Request) {
	login := strings.TrimSpace(r.FormValue("login"))
	password := r.FormValue("password")
	data := &PageData{Form: FormValues{Login: login}}

	switch {
	case !loginRe.MatchString(login):
		data.Error = "Логин: от 3 до 32 символов — латиница, цифры, «_», «.» и «-»"
	case len(password) < 6:
		data.Error = "Пароль должен быть не короче 6 символов"
	case len(password) > 72: // bcrypt учитывает только первые 72 байта
		data.Error = "Пароль слишком длинный (максимум 72 байта)"
	case password != r.FormValue("password_confirm"):
		data.Error = "Пароли не совпадают"
	}
	if data.Error != "" {
		a.render(w, r, http.StatusUnprocessableEntity, "register.html", data)
		return
	}

	// bcrypt сам добавляет соль и намеренно работает медленно,
	// чтобы подбор паролей по украденной базе был очень дорогим.
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		a.serverError(w, err)
		return
	}
	id, err := a.createUser(login, string(hash))
	if errors.Is(err, errDuplicate) {
		data.Error = "Этот логин уже занят"
		a.render(w, r, http.StatusUnprocessableEntity, "register.html", data)
		return
	}
	if err != nil {
		a.serverError(w, err)
		return
	}

	if err := a.startSession(w, r, id); err != nil {
		a.serverError(w, err)
		return
	}
	http.Redirect(w, r, "/setup", http.StatusSeeOther)
}

// ---------- Вход и выход ----------

// loginPage показывает форму входа.
func (a *App) loginPage(w http.ResponseWriter, r *http.Request) {
	if a.currentUser(r) != nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	a.render(w, r, http.StatusOK, "login.html", &PageData{})
}

// loginSubmit сверяет пароль с хэшем из базы и при успехе создаёт сессию.
// Сообщение об ошибке одинаковое для «нет логина» и «неверный пароль»,
// чтобы не подсказывать, какие логины существуют.
func (a *App) loginSubmit(w http.ResponseWriter, r *http.Request) {
	login := strings.TrimSpace(r.FormValue("login"))
	password := r.FormValue("password")

	id, hash, err := a.credentialsByLogin(login)
	if errors.Is(err, sql.ErrNoRows) {
		bcrypt.CompareHashAndPassword(dummyHash, []byte(password)) // выравниваем время ответа
	} else if err != nil {
		a.serverError(w, err)
		return
	}

	if err != nil || bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		a.render(w, r, http.StatusUnauthorized, "login.html", &PageData{
			Form:  FormValues{Login: login},
			Error: "Неверный логин или пароль",
		})
		return
	}

	if err := a.startSession(w, r, id); err != nil {
		a.serverError(w, err)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// logout удаляет сессию из базы и стирает cookie.
func (a *App) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		if err := a.deleteSession(c.Value); err != nil {
			log.Printf("выход: %v", err)
		}
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// startSession создаёт сессию в базе и кладёт её токен в cookie.
//   - HttpOnly — cookie недоступна из JavaScript (защита от кражи через XSS);
//   - SameSite=Lax — браузер не отправит cookie в POST-запросах с чужих
//     сайтов, это базовая защита от CSRF-атак;
//   - Secure — только по HTTPS (включается, если сервер работает через TLS).
func (a *App) startSession(w http.ResponseWriter, r *http.Request, userID int64) error {
	token, err := a.createSession(userID)
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		MaxAge:   int(sessionTTL.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil,
	})
	return nil
}

// currentUser возвращает вошедшего пользователя или nil.
// Ошибки базы логируются, а для пользователя это выглядит как «не вошёл».
func (a *App) currentUser(r *http.Request) *User {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return nil
	}
	u, err := a.userBySession(c.Value)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			log.Printf("проверка сессии: %v", err)
		}
		return nil
	}
	return u
}

// ---------- Middleware ----------

// authHandler — обработчик, которому уже передан текущий пользователь.
// Так каждой странице не нужно самой читать cookie и ходить в базу.
type authHandler func(w http.ResponseWriter, r *http.Request, me *User)

// requireAuth пропускает запрос дальше, только если пользователь вошёл,
// иначе перенаправляет на страницу входа.
func (a *App) requireAuth(h authHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		me := a.currentUser(r)
		if me == nil {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		h(w, r, me)
	}
}

// requireProfile дополнительно требует заполненный профиль:
// пока нет никнейма, пользователя всегда возвращает на /setup.
func (a *App) requireProfile(h authHandler) http.HandlerFunc {
	return a.requireAuth(func(w http.ResponseWriter, r *http.Request, me *User) {
		if !me.HasProfile() {
			http.Redirect(w, r, "/setup", http.StatusSeeOther)
			return
		}
		h(w, r, me)
	})
}
