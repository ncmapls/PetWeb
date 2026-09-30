// Package media хранит картинки, которые загружают пользователи
// (аватары и фотографии): проверяет формат, сохраняет на диск под
// случайным именем, отдаёт по HTTP и удаляет.
package media

import (
	"crypto/rand"
	"errors"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const (
	// MaxImageSize — максимальный размер одной картинки (5 МБ).
	MaxImageSize = 5 << 20
	// URLPrefix — адрес, по которому картинки доступны в браузере.
	URLPrefix = "/uploads/"
)

// allowedTypes — разрешённые форматы и расширение, с которым сохраняем файл.
var allowedTypes = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/gif":  ".gif",
	"image/webp": ".webp",
}

var (
	// ErrBadImage — файл не является картинкой поддерживаемого формата.
	ErrBadImage = errors.New("можно загружать только изображения JPEG, PNG, GIF или WebP")
	// ErrTooLarge — файл больше MaxImageSize.
	ErrTooLarge = errors.New("размер одного файла — не больше 5 МБ")
)

// Store — папка на диске с загруженными картинками.
type Store struct {
	dir string
}

// New создаёт хранилище в папке dir (если папки нет, она создаётся).
func New(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return &Store{dir: dir}, nil
}

// URL возвращает адрес картинки для браузера ("" — картинки нет).
func URL(name string) string {
	if name == "" {
		return ""
	}
	return URLPrefix + name
}

// Save проверяет загруженный файл и сохраняет его. Возвращает новое имя файла.
//
// Как это работает:
//  1. Тип файла определяется по первым 512 байтам содержимого
//     (http.DetectContentType), а не по имени или заголовку браузера —
//     их легко подделать и выдать скрипт за картинку.
//  2. Имя файла генерируется случайно, исходное имя от пользователя
//     не используется, поэтому нельзя записать файл «../../что-то».
//  3. O_EXCL гарантирует, что существующий файл не будет перезаписан.
func (s *Store) Save(fh *multipart.FileHeader) (string, error) {
	if fh.Size > MaxImageSize {
		return "", ErrTooLarge
	}
	src, err := fh.Open()
	if err != nil {
		return "", err
	}
	defer src.Close()

	head := make([]byte, 512)
	n, err := io.ReadFull(src, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", ErrBadImage // пустой или нечитаемый файл
	}
	ext, ok := allowedTypes[http.DetectContentType(head[:n])]
	if !ok {
		return "", ErrBadImage
	}

	// rand.Text() — 128 случайных бит; в нижнем регистре, чтобы имена
	// одинаково выглядели на любых файловых системах.
	name := strings.ToLower(rand.Text()) + ext
	dst, err := os.OpenFile(filepath.Join(s.dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return "", err
	}
	// Записываем уже прочитанное начало файла, затем остаток.
	_, err = dst.Write(head[:n])
	if err == nil {
		_, err = io.Copy(dst, src)
	}
	if closeErr := dst.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		s.Remove(name) // не оставляем на диске недописанный файл
		return "", err
	}
	return name, nil
}

// Remove удаляет картинку. filepath.Base отбрасывает любые каталоги
// из имени, поэтому удалить что-то за пределами папки хранилища нельзя.
func (s *Store) Remove(name string) {
	if name == "" {
		return
	}
	err := os.Remove(filepath.Join(s.dir, filepath.Base(name)))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("удаление файла %s: %v", name, err)
	}
}

// Handler отдаёт картинки по адресам вида /uploads/<имя>.
// Запрос самой папки ("/uploads/") отклоняется, чтобы нельзя было
// увидеть список всех файлов. Заголовок nosniff запрещает браузеру
// «угадывать» тип файла и исполнять картинку как HTML или JS.
func (s *Store) Handler() http.Handler {
	files := http.StripPrefix(URLPrefix, http.FileServer(http.Dir(s.dir)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		files.ServeHTTP(w, r)
	})
}
