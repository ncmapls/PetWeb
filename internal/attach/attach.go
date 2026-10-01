// Package attach хранит файлы, которые отправляют в чатах: фото, видео,
// голосовые, видеокружки и любые документы.
//
// Чем он отличается от пакета media (аватары и галерея профиля):
//   - файлы не публичные: их отдаёт обработчик сервера и только
//     участникам чата, поэтому своего http.Handler здесь нет;
//   - принимается любой формат, а не только картинки;
//   - файл пишется на диск по мере получения, не загружаясь целиком
//     в память, — видео может весить до 100 МБ.
package attach

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// MaxSize — максимальный размер одного файла (100 МБ).
const MaxSize = 100 << 20

var (
	// ErrTooLarge — файл больше MaxSize.
	ErrTooLarge = errors.New("файл больше 100 МБ")
	// ErrEmpty — пустой файл (например, форму отправили, не выбрав файл).
	ErrEmpty = errors.New("файл пустой")
)

// Store — папка на диске с файлами из чатов.
type Store struct {
	dir     string
	maxSize int64 // предел размера файла; тесты уменьшают его, чтобы не писать 100 МБ
}

// New создаёт хранилище в папке dir (если папки нет, она создаётся).
func New(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return &Store{dir: dir, maxSize: MaxSize}, nil
}

// File — сохранённый файл.
type File struct {
	Name string // имя в хранилище (случайное)
	Type string // MIME-тип, определённый по содержимому
	Size int64  // размер в байтах
}

// Save читает файл из r и сохраняет его под случайным именем.
//
// Как это работает:
//  1. Читаем первые 512 байт и по ним определяем тип (Detect) —
//     имени файла и заголовкам браузера не доверяем.
//  2. Создаём файл со случайным именем; O_EXCL не даёт перезаписать
//     существующий.
//  3. Копируем данные потоком: сначала уже прочитанное начало, потом
//     остаток. LimitReader пропускает не больше предела+1 байт: если
//     записался «лишний» байт, файл слишком большой.
//  4. При любой ошибке удаляем недописанный файл.
func (s *Store) Save(r io.Reader) (*File, error) {
	head := make([]byte, 512)
	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return nil, err // например, запрос оборвался или превысил лимит
	}
	if n == 0 {
		return nil, ErrEmpty
	}
	head = head[:n]

	f := &File{Name: strings.ToLower(rand.Text()), Type: Detect(head)}
	dst, err := os.OpenFile(filepath.Join(s.dir, f.Name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return nil, err
	}
	src := io.LimitReader(io.MultiReader(bytes.NewReader(head), r), s.maxSize+1)
	f.Size, err = io.Copy(dst, src)
	if closeErr := dst.Close(); err == nil {
		err = closeErr
	}
	if err == nil && f.Size > s.maxSize {
		err = ErrTooLarge
	}
	if err != nil {
		s.Remove(f.Name)
		return nil, err
	}
	return f, nil
}

// Open открывает файл для чтения. filepath.Base отбрасывает папки
// из имени, поэтому выйти за пределы хранилища нельзя.
func (s *Store) Open(name string) (*os.File, error) {
	return os.Open(filepath.Join(s.dir, filepath.Base(name)))
}

// Remove удаляет файл (пустое имя — ничего не делает).
func (s *Store) Remove(name string) {
	if name == "" {
		return
	}
	err := os.Remove(filepath.Join(s.dir, filepath.Base(name)))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("удаление файла %s: %v", name, err)
	}
}

// Detect определяет тип файла по его первым байтам.
//
// Основа — http.DetectContentType, но MP4 он узнаёт не всегда: видео
// с iPhone (MOV), записи из Safari и фото HEIC/AVIF тоже начинаются
// с «коробки» ftyp, но с другими «брендами». Поэтому контейнер ftyp
// разбираем сами: байты 4–8 — слово "ftyp", 8–12 — основной бренд.
func Detect(head []byte) string {
	if len(head) >= 12 && string(head[4:8]) == "ftyp" {
		switch string(head[8:12]) {
		case "qt  ":
			return "video/quicktime"
		case "M4A ", "M4B ":
			return "audio/mp4"
		case "avif", "avis":
			return "image/avif"
		case "heic", "heix", "hevc", "mif1", "msf1":
			return "image/heic"
		}
		return "video/mp4"
	}
	t := http.DetectContentType(head)
	// "text/plain; charset=utf-8" → "text/plain": нужен только сам тип.
	if i := strings.IndexByte(t, ';'); i >= 0 {
		t = t[:i]
	}
	return t
}
