package view

// funcs.go — функции, которые можно вызывать внутри шаблонов,
// например {{mediaURL .Avatar}} или {{birthday .BirthDate}}.

import (
	"fmt"
	"html/template"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ncmapls/PetWeb/internal/media"
)

var funcs = template.FuncMap{
	"mediaURL": media.URL, // имя файла картинки -> адрес для <img src>
	"initial":  initial,
	"birthday": func(date string) string { return birthday(date, time.Now()) },
	"today":    func() string { return time.Now().Format(time.DateOnly) },
}

// initial возвращает первую букву имени заглавной — её рисуем
// в кружке аватара, когда нет фото.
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

// birthday форматирует "2000-03-12" как "12 марта 2000 (26 лет)".
// Возраст считается с учётом того, был ли уже день рождения в этом году.
// now передаётся параметром, чтобы функцию было удобно тестировать.
func birthday(date string, now time.Time) string {
	d, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return ""
	}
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
