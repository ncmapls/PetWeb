package view

// funcs.go — функции, которые можно вызывать внутри шаблонов,
// например {{mediaURL .Avatar}} или {{birthday .BirthDate}}.

import (
	"fmt"
	"html/template"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ncmapls/PetWeb/internal/attach"
	"github.com/ncmapls/PetWeb/internal/media"
	"github.com/ncmapls/PetWeb/internal/model"
)

var funcs = template.FuncMap{
	"mediaURL": media.URL, // имя файла картинки -> адрес для <img src>
	"initial":  initial,
	"birthday": func(date string) string { return birthday(date, time.Now()) },
	"today":    func() string { return time.Now().Format(time.DateOnly) },

	// Для чатов.
	"clock":       func(t time.Time) string { return t.Format("15:04") },      // время сообщения
	"isoTime":     func(t time.Time) string { return t.Format(time.RFC3339) }, // для <time datetime>
	"listTime":    func(t time.Time) string { return listTime(t, time.Now()) },
	"fileSize":    fileSize,
	"duration":    duration,
	"waveform":    waveform,
	"linkify":     linkify,
	"maxFileSize": func() int64 { return attach.MaxSize },
	"stickerURL":  StickerURL,
	"emojiCount":  emojiCount,
	"userSticker": func(ref string) bool { _, ok := model.UserStickerFile(ref); return ok },
}

// StickerURL — адрес картинки стикера по ссылке из сообщения:
// встроенные лежат среди статики (web/static/stickers), свои —
// в хранилище картинок, как аватары.
func StickerURL(ref string) string {
	if model.IsBuiltinSticker(ref) {
		return "/static/stickers/" + ref + ".svg"
	}
	if file, ok := model.UserStickerFile(ref); ok {
		return media.URL(file)
	}
	return ""
}

// maxBigEmoji — сколько эмодзи подряд ещё показываются крупно.
const maxBigEmoji = 3

// emojiCount сообщает, сколько эмодзи в тексте, если текст состоит
// только из эмодзи (пробелы не в счёт) и их не больше трёх; иначе 0.
// Такие сообщения показываются крупно и без пузыря, как в Telegram.
//
// Один эмодзи бывает собран из нескольких символов Unicode:
//   - 👍🏽 — жест + оттенок кожи (модификатор);
//   - ❤️ — сердце + «показать цветным» (U+FE0F);
//   - 👨‍👩‍👧 — несколько эмодзи, склеенных невидимым ZWJ (U+200D);
//   - 🇷🇺 — флаг из двух «региональных букв».
//
// Поэтому считаем не символы, а «основы»: модификаторы и склеенное
// через ZWJ отдельно не считаются.
func emojiCount(s string) int {
	count, regional := 0, 0
	joined := false // предыдущий символ — ZWJ: следующий эмодзи — часть того же
	for _, r := range s {
		switch {
		case unicode.IsSpace(r):
		case r == 0x200D: // ZWJ
			joined = true
		case r == 0xFE0F || r == 0xFE0E || (r >= 0x1F3FB && r <= 0x1F3FF): // вариант показа, оттенок кожи
		case r >= 0x1F1E6 && r <= 0x1F1FF: // «региональная буква»: пара — один флаг
			if regional++; regional%2 == 1 {
				count++
			}
		case isEmoji(r):
			if !joined {
				count++
			}
			joined = false
		default:
			return 0 // обычный текст — значит, не «только эмодзи»
		}
	}
	if count > maxBigEmoji {
		return 0
	}
	return count
}

// isEmoji — символ из блоков Unicode, где живут эмодзи.
func isEmoji(r rune) bool {
	return r >= 0x1F300 && r <= 0x1FAFF || // смайлы, люди, животные, еда, предметы…
		r >= 0x2600 && r <= 0x27BF || // ☀ ☕ ✨ ❤ и другие «старые» символы
		r >= 0x1F000 && r <= 0x1F2FF || // 🀄 🃏 🆗 и т.п.
		r >= 0x2B00 && r <= 0x2BFF || // ⭐ ⬆ ⭕
		r >= 0x2194 && r <= 0x2199 || r == 0x21A9 || r == 0x21AA || // стрелки-эмодзи ↔ ↩ (а не текстовая →)
		r == 0x203C || r == 0x2049 || r == 0x00A9 || r == 0x00AE || r == 0x2122 ||
		r == 0x231A || r == 0x231B || r == 0x2328 || r >= 0x23E9 && r <= 0x23FA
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

// ---------- Чаты ----------

var ruWeekdays = [...]string{"Вс", "Пн", "Вт", "Ср", "Чт", "Пт", "Сб"}

// listTime — время последнего сообщения в списке чатов, как в Telegram:
// сегодня — «14:05», в последние 6 дней — день недели, раньше — дата.
// Дни считаются по календарю, а не по 24 часам: вчерашнее сообщение
// в 23:59 — это уже «вчера», даже если прошла минута.
func listTime(t, now time.Time) string {
	day := func(x time.Time) time.Time {
		y, m, d := x.Date()
		return time.Date(y, m, d, 0, 0, 0, 0, x.Location())
	}
	// Round: при переходе на летнее время в сутках бывает 23 или 25 часов.
	days := int(math.Round(day(now).Sub(day(t)).Hours() / 24))
	switch {
	case days <= 0:
		return t.Format("15:04")
	case days < 7:
		return ruWeekdays[t.Weekday()]
	default:
		return t.Format("02.01.06")
	}
}

// fileSize — размер файла для людей: «850 Б», «1,5 КБ», «12 МБ».
// Дробная часть — только у маленьких чисел, и через запятую, как принято
// в русском языке.
func fileSize(n int64) string {
	units := [...]string{"Б", "КБ", "МБ", "ГБ"}
	v, i := float64(n), 0
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d Б", n)
	}
	digits := 1
	if v >= 10 {
		digits = 0
	}
	s := strings.TrimSuffix(strconv.FormatFloat(v, 'f', digits, 64), ".0")
	return strings.Replace(s, ".", ",", 1) + " " + units[i]
}

// duration — длительность записи: «0:07», «1:05», «1:02:03».
func duration(sec int) string {
	if sec >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", sec/3600, sec/60%60, sec%60)
	}
	return fmt.Sprintf("%d:%02d", sec/60, sec%60)
}

// waveform превращает «волну» голосового ("0379…", цифра на столбик)
// в высоты столбиков в процентах. Самый тихий столбик — 15%, чтобы его
// было видно. Если волны нет, рисуется ровная полоска.
func waveform(s string) []int {
	if s == "" {
		s = strings.Repeat("1", 40)
	}
	bars := make([]int, 0, len(s))
	for _, c := range s {
		if c >= '0' && c <= '9' {
			bars = append(bars, 15+int(c-'0')*85/9)
		}
	}
	return bars
}

// urlRe находит в тексте ссылки http:// и https://.
var urlRe = regexp.MustCompile(`https?://[^\s<>"']+`)

// linkify делает ссылки в тексте сообщения кликабельными.
//
// Результат — template.HTML, то есть шаблон вставит его как есть, без
// экранирования. Поэтому экранируем всё сами: и обычный текст, и адрес
// ссылки (HTMLEscapeString заменяет <, >, &, кавычки). Схема адреса —
// только http(s), так что ссылку вида javascript:… сюда не подсунуть.
// Знаки препинания в конце («…смотри https://go.dev.») в ссылку не входят.
func linkify(text string) template.HTML {
	var b strings.Builder
	last := 0
	for _, loc := range urlRe.FindAllStringIndex(text, -1) {
		link := strings.TrimRight(text[loc[0]:loc[1]], ".,;:!?")
		// Закрывающая скобка — часть ссылки, только если в ней есть открывающая.
		if strings.HasSuffix(link, ")") && !strings.Contains(link, "(") {
			link = strings.TrimSuffix(link, ")")
		}
		end := loc[0] + len(link)
		b.WriteString(template.HTMLEscapeString(text[last:loc[0]]))
		escaped := template.HTMLEscapeString(link)
		b.WriteString(`<a href="` + escaped + `" target="_blank" rel="noopener noreferrer">` + escaped + `</a>`)
		last = end
	}
	b.WriteString(template.HTMLEscapeString(text[last:]))
	return template.HTML(b.String())
}
