package model

// text.go — мелкие помощники для текста, который вводят люди.

import "strings"

// NormalizeText убирает пробелы по краям и заменяет переносы строк
// Windows (\r\n) на обычные (\n): браузер присылает из <textarea> именно \r\n.
func NormalizeText(s string) string {
	return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
}

// FirstLine возвращает первую строку текста, обрезанную до max символов.
// Работает по символам (rune), а не байтам, чтобы не разрезать кириллицу.
// Нужна для подписей в списках: «о себе» в поиске, текст в списке чатов.
func FirstLine(s string, max int) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if runes := []rune(s); len(runes) > max {
		return string(runes[:max]) + "…"
	}
	return s
}
