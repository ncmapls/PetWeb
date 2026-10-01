// Package view отрисовывает HTML-страницы из шаблонов html/template.
//
// Шаблоны лежат в web/templates и делятся на три вида:
//   - layouts/  — каркасы: "app" (интерфейс после входа) и "auth"
//     (вход, регистрация, первое заполнение профиля);
//   - partials/ — переиспользуемые кусочки: <head>, иконки, аватар, формы,
//     сообщение и строка списка чатов;
//   - pages/    — сами страницы. Каждая задаёт блоки "title" и "content",
//     а каркас вставляет их в нужные места.
//
// Кроме целых страниц Renderer умеет рисовать отдельные кусочки
// (Fragment): например, одно сообщение, которое сервер отправляет
// в открытую вкладку, когда оно приходит.
package view

import (
	"bytes"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"

	"github.com/ncmapls/PetWeb/internal/model"
)

// Имена страниц. В обработчиках используются эти константы, а не строки,
// чтобы опечатку в имени поймал компилятор.
const (
	PageLogin    = "login.html"
	PageRegister = "register.html"
	PageSetup    = "setup.html"
	PageHome     = "home.html"
	PageProfile  = "profile.html"
	PageSettings = "settings.html"
	PageChat     = "chat.html"
	PageNotFound = "not_found.html"
)

var pages = []string{
	PageLogin, PageRegister, PageSetup,
	PageHome, PageProfile, PageSettings, PageChat, PageNotFound,
}

// Form — значения, введённые в форму. При ошибке форма показывается
// снова, и человеку не нужно вводить всё заново. Поля профиля
// (Nickname, About, BirthDate) приходят из встроенного model.ProfileInput,
// поэтому в шаблоне они доступны как .Form.Nickname и т.д.
type Form struct {
	Login string
	model.ProfileInput
}

// Page — данные для шаблона. Одна структура на все страницы:
// каждая берёт только нужные ей поля.
type Page struct {
	Me      *model.User   // вошедший пользователь (nil на страницах входа/регистрации)
	Error   string        // текст ошибки над кнопкой формы
	Form    Form          // введённые значения формы
	Profile *model.User   // чей профиль открыт (страница /u/{nickname})
	Photos  []model.Photo // фотографии этого профиля
	IsOwn   bool          // открыт свой профиль — показываем кнопки управления

	Dialogs  []Dialog    // список чатов в левой панели
	Peer     *model.User // с кем открыт чат (страница /chat/{nickname})
	Messages []Message   // сообщения этого чата, от старых к новым
	HasMore  bool        // в чате есть сообщения старше показанных
}

// Renderer хранит заранее разобранные шаблоны всех страниц.
type Renderer struct {
	templates map[string]*template.Template
	fragments *template.Template // только partials — для Fragment
}

// New разбирает шаблоны один раз при старте, чтобы не делать этого
// на каждый запрос. fsys — папка web/templates.
//
// Для каждой страницы создаётся отдельный набор: все layouts и partials
// плюс файл самой страницы. Отдельные наборы нужны, потому что у всех
// страниц блоки называются одинаково ("title", "content") и в общем
// наборе перезаписали бы друг друга.
func New(fsys fs.FS) (*Renderer, error) {
	r := &Renderer{templates: make(map[string]*template.Template, len(pages))}
	for _, page := range pages {
		t, err := template.New(page).Funcs(funcs).
			ParseFS(fsys, "layouts/*.html", "partials/*.html", "pages/"+page)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", page, err)
		}
		r.templates[page] = t
	}
	fragments, err := template.New("fragments").Funcs(funcs).ParseFS(fsys, "partials/*.html")
	if err != nil {
		return nil, fmt.Errorf("partials: %w", err)
	}
	r.fragments = fragments
	return r, nil
}

// Fragment отрисовывает в строку один кусочек из partials — например,
// "message" (сообщение) или "dialog" (строку списка чатов). Сервер
// отправляет такой HTML браузеру, а JS вставляет его в страницу: так
// разметка сообщения описана в одном месте — в шаблоне, а не ещё и в JS.
func (r *Renderer) Fragment(name string, data any) (string, error) {
	var buf bytes.Buffer
	if err := r.fragments.ExecuteTemplate(&buf, name, data); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// Render отрисовывает страницу с HTTP-статусом status.
// HTML сначала собирается в буфер: если шаблон упадёт на середине,
// вызывающий код ещё сможет ответить ошибкой 500, а не половиной страницы.
func (r *Renderer) Render(w http.ResponseWriter, status int, page string, data *Page) error {
	t, ok := r.templates[page]
	if !ok {
		return fmt.Errorf("неизвестная страница %q", page)
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, page, data); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	buf.WriteTo(w) // ошибка здесь — обрыв связи с клиентом, исправить её уже нельзя
	return nil
}
