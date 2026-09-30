// Package view отрисовывает HTML-страницы из шаблонов html/template.
//
// Шаблоны лежат в web/templates и делятся на три вида:
//   - layouts/  — каркасы: "app" (интерфейс после входа) и "auth"
//     (вход, регистрация, первое заполнение профиля);
//   - partials/ — переиспользуемые кусочки: <head>, иконки, аватар, формы;
//   - pages/    — сами страницы. Каждая задаёт блоки "title" и "content",
//     а каркас вставляет их в нужные места.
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
	PageNotFound = "not_found.html"
)

var pages = []string{
	PageLogin, PageRegister, PageSetup,
	PageHome, PageProfile, PageSettings, PageNotFound,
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
}

// Renderer хранит заранее разобранные шаблоны всех страниц.
type Renderer struct {
	templates map[string]*template.Template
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
	return r, nil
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
