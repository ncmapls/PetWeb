package model

import (
	"strings"
	"testing"
	"time"
)

// TestValidateCredentials проверяет правила для логина и пароля.
func TestValidateCredentials(t *testing.T) {
	tests := []struct {
		name, login, password, confirm string
		ok                             bool
	}{
		{"всё верно", "alice", "secret1", "secret1", true},
		{"логин с точкой и дефисом", "a.b-c_d", "secret1", "secret1", true},
		{"короткий логин", "al", "secret1", "secret1", false},
		{"кириллица в логине", "алиса", "secret1", "secret1", false},
		{"короткий пароль", "alice", "12345", "12345", false},
		{"пароль длиннее 72 байт", "alice", strings.Repeat("x", 73), strings.Repeat("x", 73), false},
		{"пароли не совпадают", "alice", "secret1", "secret2", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateCredentials(tt.login, tt.password, tt.confirm)
			if (err == nil) != tt.ok {
				t.Errorf("ожидали ok=%v, получили ошибку %v", tt.ok, err)
			}
		})
	}
}

// TestProfileInputValidate проверяет правила для полей профиля.
func TestProfileInputValidate(t *testing.T) {
	now := time.Date(2026, 9, 30, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name string
		in   ProfileInput
		ok   bool
	}{
		{"всё заполнено", ProfileInput{Nickname: "Alice_W", About: "Привет", BirthDate: "2000-03-12"}, true},
		{"только никнейм", ProfileInput{Nickname: "bob"}, true},
		{"никнейм с @ и пробелами", ProfileInput{Nickname: "  @bob  "}, true},
		{"никнейм с цифры", ProfileInput{Nickname: "1bob"}, false},
		{"короткий никнейм", ProfileInput{Nickname: "bo"}, false},
		{"кириллица в никнейме", ProfileInput{Nickname: "боб"}, false},
		{"«о себе» ровно 500 символов", ProfileInput{Nickname: "bob", About: strings.Repeat("я", 500)}, true},
		{"«о себе» длиннее 500", ProfileInput{Nickname: "bob", About: strings.Repeat("я", 501)}, false},
		{"дата в будущем", ProfileInput{Nickname: "bob", BirthDate: "2030-01-01"}, false},
		{"дата до 1900", ProfileInput{Nickname: "bob", BirthDate: "1899-12-31"}, false},
		{"дата не в том формате", ProfileInput{Nickname: "bob", BirthDate: "12.03.2000"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.in.Normalize().Validate(now)
			if (err == nil) != tt.ok {
				t.Errorf("ожидали ok=%v, получили ошибку %v", tt.ok, err)
			}
		})
	}
}

// TestProfileInputNormalize проверяет очистку ввода.
func TestProfileInputNormalize(t *testing.T) {
	got := ProfileInput{Nickname: " @Bob ", About: "  строка 1\r\nстрока 2 ", BirthDate: " 2000-01-02 "}.Normalize()
	want := ProfileInput{Nickname: "Bob", About: "строка 1\nстрока 2", BirthDate: "2000-01-02"}
	if got != want {
		t.Errorf("получили %+v, ожидали %+v", got, want)
	}
}
