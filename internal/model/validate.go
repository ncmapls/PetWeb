package model

// validate.go — правила проверки логина, пароля и полей профиля.
// Они собраны здесь, а не в обработчиках HTTP, чтобы их можно было
// легко протестировать и переиспользовать.

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Ограничения на вводимые данные.
const (
	MinPasswordLen = 6
	MaxPasswordLen = 72  // bcrypt учитывает только первые 72 байта пароля
	MaxAboutLen    = 500 // символов в поле «О себе»
)

var (
	// loginRe — логин: 3–32 символа, латиница, цифры, "_", "." и "-".
	loginRe = regexp.MustCompile(`^[a-zA-Z0-9_.-]{3,32}$`)
	// nicknameRe — никнейм: 3–32 символа, латиница, цифры и "_",
	// первая — буква. Правило похоже на username в Telegram.
	nicknameRe = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{2,31}$`)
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
	Nickname  string
	About     string
	BirthDate string // "ГГГГ-ММ-ДД" или ""
}

// Normalize приводит ввод к единому виду: убирает пробелы по краям
// и ведущий "@" у никнейма, заменяет переносы строк Windows (\r\n) на \n.
func (p ProfileInput) Normalize() ProfileInput {
	return ProfileInput{
		Nickname:  strings.TrimPrefix(strings.TrimSpace(p.Nickname), "@"),
		About:     strings.TrimSpace(strings.ReplaceAll(p.About, "\r\n", "\n")),
		BirthDate: strings.TrimSpace(p.BirthDate),
	}
}

// Validate проверяет поля профиля. now — текущее время, чтобы дата
// рождения не оказалась в будущем. Это параметр, а не time.Now()
// внутри функции, чтобы в тестах можно было подставить любую дату.
func (p ProfileInput) Validate(now time.Time) error {
	if !nicknameRe.MatchString(p.Nickname) {
		return ValidationError("Никнейм: от 3 до 32 символов — латиница, цифры и «_», начинается с буквы")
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
