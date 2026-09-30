package main

// render.go — загрузка HTML-шаблонов, их отрисовка и вспомогательные
// функции, доступные внутри шаблонов.

import (
	"bytes"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

// FormValues — значения, введённые в форму. При ошибке форма
// показывается снова, и пользователю не нужно вводить всё заново.
type FormValues struct {
	Login     string
	Nickname  string
	About     string
	BirthDate string
}

// PageData — все данные, которые обработчик передаёт в шаблон страницы.
// Одна структура на все страницы: каждая берёт только нужные поля.
type PageData struct {
	Me      *User      // вошедший пользователь (nil на страницах входа/регистрации)
	Error   string     // текст ошибки для показа над кнопкой формы
	Form    FormValues // введённые значения формы
	Profile *User      // чей профиль открыт (страница /u/{nickname})
	Photos  []Photo    // фотографии этого профиля
	IsOwn   bool       // открыт свой профиль — показываем кнопки управления
}

// pages — список страниц. Каждая лежит в templates/pages/ и
// встраивается в один из общих каркасов из templates/layouts/.
var pages = []string{
	"login.html", "register.html", "setup.html",
	"home.html", "profile.html", "settings.html", "not_found.html",
}

// loadTemplates один раз при старте разбирает все шаблоны.
//
// Для каждой страницы создаётся отдельный набор: общие layouts/*.html
// (каркасы "auth" и "app", иконки, аватар, форма профиля) плюс файл
// самой страницы. Страница определяет блоки "title" и "content",
// а каркас вставляет их в нужные места. Отдельные наборы нужны, потому
// что у всех страниц блоки называются одинаково и иначе бы перезаписали
// друг друга.
func loadTemplates() (map[string]*template.Template, error) {
	tpls := make(map[string]*template.Template, len(pages))
	for _, page := range pages {
		t, err := template.New(page).Funcs(templateFuncs).
			ParseFS(assets, "templates/layouts/*.html", "templates/pages/"+page)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", page, err)
		}
		tpls[page] = t
	}
	return tpls, nil
}

// render отрисовывает страницу с нужным HTTP-статусом.
// HTML сначала собирается в буфер: если шаблон упадёт на середине,
// пользователь получит нормальную ошибку 500, а не половину страницы.
func (a *App) render(w http.ResponseWriter, r *http.Request, status int, page string, data *PageData) {
	if data.Error == "" {
		data.Error = popFlash(w, r)
	}
	var buf bytes.Buffer
	if err := a.templates[page].ExecuteTemplate(&buf, page, data); err != nil {
		a.serverError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	buf.WriteTo(w)
}

// serverError пишет подробности в лог, а пользователю показывает
// общее сообщение, не раскрывая внутреннее устройство сервера.
func (a *App) serverError(w http.ResponseWriter, err error) {
	log.Printf("ошибка сервера: %v", err)
	http.Error(w, "Что-то пошло не так. Попробуйте ещё раз.", http.StatusInternalServerError)
}

// ---------- Flash-сообщения ----------
// После POST-запроса мы делаем редирект (шаблон Post/Redirect/Get),
// чтобы обновление страницы не отправляло форму повторно. Сообщение
// об ошибке переживает редирект в короткоживущей cookie и удаляется
// сразу после показа.

const flashCookie = "petweb_flash"

func setFlash(w http.ResponseWriter, msg string) {
	http.SetCookie(w, &http.Cookie{Name: flashCookie, Value: url.QueryEscape(msg), Path: "/", MaxAge: 60, HttpOnly: true})
}

func popFlash(w http.ResponseWriter, r *http.Request) string {
	c, err := r.Cookie(flashCookie)
	if err != nil {
		return ""
	}
	http.SetCookie(w, &http.Cookie{Name: flashCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
	msg, _ := url.QueryUnescape(c.Value)
	return msg
}

// ---------- Функции для шаблонов ----------

// templateFuncs — функции, которые можно вызывать в шаблонах,
// например {{avatarURL .Avatar}} или {{birthday .BirthDate}}.
var templateFuncs = template.FuncMap{
	"avatarURL":   avatarURL,
	"avatarColor": avatarColor,
	"initial":     initial,
	"birthday":    formatBirthday,
	"uploadURL":   func(name string) string { return "/uploads/" + name },
	"today":       func() string { return time.Now().Format(time.DateOnly) },
}

// avatarURL превращает имя файла аватара в URL ("" — аватара нет).
func avatarURL(name string) string {
	if name == "" {
		return ""
	}
	return "/uploads/" + name
}

// avatarColor выбирает один из 7 цветов для кружка без фото.
// Цвет зависит от id, поэтому у человека он всегда один и тот же.
func avatarColor(id int64) int { return int(id % 7) }

// initial возвращает первую букву имени заглавной — её рисуем в кружке.
func initial(s string) string {
	r, _ := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError {
		return "?"
	}
	return strings.ToUpper(string(r))
}

var ruMonths = [...]string{
	"января", "февраля", "марта", "апреля", "мая", "июня",
	"июля", "августа", "сентября", "октября", "ноября", "декабря",
}

// formatBirthday форматирует "2000-03-12" как "12 марта 2000 (25 лет)".
// Возраст считается с учётом того, был ли уже день рождения в этом году.
func formatBirthday(date string) string {
	d, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return ""
	}
	now := time.Now()
	age := now.Year() - d.Year()
	if now.Month() < d.Month() || (now.Month() == d.Month() && now.Day() < d.Day()) {
		age--
	}
	return fmt.Sprintf("%d %s %d (%d %s)", d.Day(), ruMonths[d.Month()-1], d.Year(), age, ruYears(age))
}

// ruYears подбирает форму слова: 1 год, 2 года, 5 лет, 11 лет, 21 год.
func ruYears(n int) string {
	switch {
	case n%100 >= 11 && n%100 <= 14:
		return "лет"
	case n%10 == 1:
		return "год"
	case n%10 >= 2 && n%10 <= 4:
		return "года"
	default:
		return "лет"
	}
}
