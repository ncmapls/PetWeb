package model

// text.go — мелкие помощники для текста, который вводят люди.

import (
	"strings"
	"unicode"
)

// NormalizeText убирает пробелы по краям и заменяет переносы строк
// Windows (\r\n) на обычные (\n): браузер присылает из <textarea> именно \r\n.
func NormalizeText(s string) string {
	return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
}

// NormalizeName приводит имя к одной аккуратной строке: выбрасывает
// невидимые управляющие символы, а пробелы и переносы между словами
// заменяет одним пробелом: "  Иван \n  Петров " → "Иван Петров".
// strings.Fields режет строку по любым пробельным символам, а Join
// склеивает слова обратно через один пробел.
func NormalizeName(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && !unicode.IsSpace(r) {
			return -1 // -1 означает «выбросить символ»
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	return strings.Join(strings.Fields(s), " ")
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
