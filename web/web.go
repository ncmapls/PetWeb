// Package web — фронтенд PetWeb: HTML-шаблоны и статика (CSS, JS).
//
// Файлы вшиваются в бинарник директивой go:embed, поэтому для запуска
// сервера достаточно одного исполняемого файла. go:embed видит только
// файлы рядом с собой и глубже, поэтому этот .go-файл лежит в папке web/.
package web

import (
	"embed"
	"io/fs"
)

//go:embed templates static
var files embed.FS

var (
	// Templates — HTML-шаблоны: layouts/, partials/, pages/.
	Templates = sub("templates")
	// Static — CSS и JS, сервер отдаёт их по адресу /static/.
	Static = sub("static")
)

// sub возвращает содержимое одной папки как отдельную файловую систему.
func sub(dir string) fs.FS {
	f, err := fs.Sub(files, dir)
	if err != nil {
		panic(err) // невозможно: папки проверяются при компиляции
	}
	return f
}
