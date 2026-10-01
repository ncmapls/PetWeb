package attach

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// pngPixel — минимальная корректная PNG-картинка 1×1.
var pngPixel = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89" +
	"\x00\x00\x00\rIDATx\x9cc\xf8\x0f\x00\x00\x01\x01\x00\x05\x18\xd8N\x00\x00\x00\x00IEND\xaeB`\x82")

func newTestStore(t *testing.T) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	s, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s, dir
}

func TestSaveOpenRemove(t *testing.T) {
	s, dir := newTestStore(t)

	// Файл больше 512 байт: проверяем, что начало и остаток склеились верно.
	content := append(append([]byte{}, pngPixel...), bytes.Repeat([]byte("x"), 2000)...)
	f, err := s.Save(bytes.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	if f.Type != "image/png" || f.Size != int64(len(content)) {
		t.Errorf("получили тип %q и размер %d", f.Type, f.Size)
	}

	r, err := s.Open(f.Name)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(r)
	r.Close()
	if !bytes.Equal(got, content) {
		t.Error("содержимое файла изменилось при сохранении")
	}

	s.Remove(f.Name)
	if _, err := os.Stat(filepath.Join(dir, f.Name)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("файл не удалился: %v", err)
	}
}

func TestSaveLimits(t *testing.T) {
	s, dir := newTestStore(t)
	s.maxSize = 1000

	if _, err := s.Save(strings.NewReader("")); !errors.Is(err, ErrEmpty) {
		t.Errorf("пустой файл: ожидали ErrEmpty, получили %v", err)
	}
	if _, err := s.Save(bytes.NewReader(make([]byte, 1000))); err != nil {
		t.Errorf("файл ровно на пределе должен сохраняться: %v", err)
	}
	if _, err := s.Save(bytes.NewReader(make([]byte, 1001))); !errors.Is(err, ErrTooLarge) {
		t.Errorf("слишком большой файл: ожидали ErrTooLarge, получили %v", err)
	}
	// На диске остался только файл, который прошёл проверку.
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("в папке %d файлов, ожидали 1: недописанные файлы должны удаляться", len(entries))
	}
}

func TestOpenCannotEscapeDir(t *testing.T) {
	s, _ := newTestStore(t)
	if _, err := s.Open("../attach.go"); err == nil {
		t.Error("Open не должен открывать файлы за пределами хранилища")
	}
}

// ftyp собирает начало MP4-подобного файла с заданным основным брендом.
func ftyp(brand string) []byte {
	return append([]byte("\x00\x00\x00\x18ftyp"+brand+"\x00\x00\x00\x00"), []byte("isommp42")...)
}

func TestDetect(t *testing.T) {
	cases := []struct {
		name string
		head []byte
		want string
	}{
		{"PNG", pngPixel, "image/png"},
		{"MP4", ftyp("isom"), "video/mp4"},
		{"MOV с iPhone", ftyp("qt  "), "video/quicktime"},
		{"M4A", ftyp("M4A "), "audio/mp4"},
		{"HEIC", ftyp("heic"), "image/heic"},
		{"WebM", []byte("\x1a\x45\xdf\xa3\x01\x00\x00\x00"), "video/webm"},
		{"Ogg", []byte("OggS\x00\x02\x00\x00"), "application/ogg"},
		{"текст — без charset", []byte("просто текст"), "text/plain"},
		{"HTML", []byte("<!DOCTYPE html><script>alert(1)</script>"), "text/html"},
	}
	for _, tt := range cases {
		if got := Detect(tt.head); got != tt.want {
			t.Errorf("%s: получили %q, ожидали %q", tt.name, got, tt.want)
		}
	}
}
