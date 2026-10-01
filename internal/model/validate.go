package model

// validate.go — правила проверки логина, пароля, полей профиля
// и сообщений. Они собраны здесь, а не в обработчиках HTTP, чтобы
// их можно было легко протестировать и переиспользовать.

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Ограничения на вводимые данные.
const (
	MinPasswordLen = 6
	MaxPasswordLen = 72  // bcrypt учитывает только первые 72 байта пароля
	MaxNicknameLen = 64  // символов в никнейме — как имя в Telegram
	MaxAboutLen    = 500 // символов в поле «О себе»

	MaxMessageLen  = 4096 // символов в сообщении — как в Telegram
	MaxFileNameLen = 200  // символов в имени присланного файла
	MaxDuration    = 3600 // секунд в голосовом или кружке
	MaxWaveformLen = 100  // столбиков в «волне» голосового
)

var (
	// loginRe — логин: 3–32 символа, латиница, цифры, "_", "." и "-".
	loginRe = regexp.MustCompile(`^[a-zA-Z0-9_.-]{3,32}$`)
	// tagRe — тег: 3–32 символа, латиница, цифры и "_", первая — буква.
	// Правило похоже на username в Telegram.
	tagRe = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{2,31}$`)
)

// ValidationError — ошибка во введённых данных. Её текст написан
// для человека и показывается прямо в форме.
type ValidationError string

func (e ValidationError) Error() string { return string(e) }

// ValidateCredentials проверяет логин и пароль при регистрации.
// confirm — повтор пароля из второго поля формы.
func ValidateCredentials(login, password, confirm string) error {
	switch {
	case !loginRe.MatchString(login):
		return ValidationError("Логин: от 3 до 32 символов — латиница, цифры, «_», «.» и «-»")
	case len(password) < MinPasswordLen:
		return ValidationError(fmt.Sprintf("Пароль должен быть не короче %d символов", MinPasswordLen))
	case len(password) > MaxPasswordLen:
		return ValidationError(fmt.Sprintf("Пароль слишком длинный (максимум %d байта)", MaxPasswordLen))
	case password != confirm:
		return ValidationError("Пароли не совпадают")
	}
	return nil
}

// ProfileInput — поля формы профиля (всё, кроме аватара).
type ProfileInput struct {
	Nickname  string // имя для показа — любое
	Tag       string // уникальный @тег — латиница
	About     string
	BirthDate string // "ГГГГ-ММ-ДД" или ""
}

// Normalize приводит ввод к единому виду: в никнейме убирает лишние
// пробелы и невидимые управляющие символы, у тега — пробелы по краям
// и ведущий "@", в «о себе» заменяет переносы строк Windows (\r\n) на \n.
func (p ProfileInput) Normalize() ProfileInput {
	return ProfileInput{
		Nickname:  NormalizeName(p.Nickname),
		Tag:       strings.TrimPrefix(strings.TrimSpace(p.Tag), "@"),
		About:     NormalizeText(p.About),
		BirthDate: strings.TrimSpace(p.BirthDate),
	}
}

// Validate проверяет поля профиля. now — текущее время, чтобы дата
// рождения не оказалась в будущем. Это параметр, а не time.Now()
// внутри функции, чтобы в тестах можно было подставить любую дату.
func (p ProfileInput) Validate(now time.Time) error {
	if p.Nickname == "" {
		return ValidationError("Укажите никнейм — так вас будут видеть другие")
	}
	if utf8.RuneCountInString(p.Nickname) > MaxNicknameLen {
		return ValidationError(fmt.Sprintf("Никнейм — не длиннее %d символов", MaxNicknameLen))
	}
	if !tagRe.MatchString(p.Tag) {
		return ValidationError("Тег: от 3 до 32 символов — латиница, цифры и «_», начинается с буквы")
	}
	if utf8.RuneCountInString(p.About) > MaxAboutLen {
		return ValidationError(fmt.Sprintf("Поле «О себе» — не длиннее %d символов", MaxAboutLen))
	}
	if p.BirthDate != "" {
		d, err := time.Parse(time.DateOnly, p.BirthDate)
		if err != nil {
			return ValidationError("Некорректная дата рождения")
		}
		if d.Year() < 1900 || d.After(now) {
			return ValidationError("Дата рождения должна быть между 1900 годом и сегодняшним днём")
		}
	}
	return nil
}

// ---------- Сообщения ----------

// ValidateText проверяет длину текста сообщения (уже после NormalizeText).
func ValidateText(text string) error {
	if utf8.RuneCountInString(text) > MaxMessageLen {
		return ValidationError(fmt.Sprintf("Сообщение слишком длинное: максимум %d символов", MaxMessageLen))
	}
	return nil
}

// CleanFileName делает безопасным имя файла, которое прислал браузер:
// оставляет только имя без папок (некоторые браузеры присылают полный путь
// с "\"), выбрасывает управляющие символы (переносы строк и т.п.) и
// обрезает слишком длинное. Имя нужно только чтобы показать его в чате
// и подставить при скачивании — на диске файл всё равно хранится
// под случайным именем.
func CleanFileName(name string) string {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1 // -1 означает «выбросить символ»
		}
		return r
	}, strings.ToValidUTF8(name, ""))
	name = strings.TrimSpace(name)
	if runes := []rune(name); len(runes) > MaxFileNameLen {
		name = string(runes[:MaxFileNameLen])
	}
	if name == "" || name == "." || name == ".." {
		return "file"
	}
	return name
}

// ParseDuration читает длительность записи в секундах. Её присылает
// браузер: он знает, сколько длилась запись. Некорректное значение
// превращается в 0 — это не повод отклонять само сообщение.
func ParseDuration(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 0 || n > MaxDuration {
		return 0
	}
	return n
}

// CleanWaveform пропускает только корректную «волну» голосового:
// до MaxWaveformLen цифр, каждая — высота столбика от 0 до 9.
// Всё остальное заменяется пустой строкой: голосовое покажется без волны.
func CleanWaveform(s string) string {
	if len(s) > MaxWaveformLen {
		return ""
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return ""
		}
	}
	return s
}
