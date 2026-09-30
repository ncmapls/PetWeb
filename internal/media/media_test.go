package media

import (
	"bytes"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// pngPixel — минимальная корректная PNG-картинка 1×1.
var pngPixel = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89" +
	"\x00\x00\x00\rIDATx\x9cc\xf8\x0f\x00\x00\x01\x01\x00\x05\x18\xd8N\x00\x00\x00\x00IEND\xaeB`\x82")

// fileHeader собирает multipart-форму с одним файлом, как её прислал бы
// браузер, и возвращает заголовок этого файла.
func fileHeader(t *testing.T, filename string, content []byte) *multipart.FileHeader {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	fw.Write(content)
	mw.Close()

	form, err := multipart.NewReader(&body, mw.Boundary()).ReadForm(1 << 20)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { form.RemoveAll() })
	return form.File["file"][0]
}

func TestSaveAndRemove(t *testing.T) {
	dir := t.TempDir()
	s, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}

	// Расширение выбирается по содержимому, а не по имени файла.
	name, err := s.Save(fileHeader(t, "photo.gif", pngPixel))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(name, ".png") {
		t.Errorf("ожидали расширение .png, получили %q", name)
	}
	if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
		t.Fatalf("файл не сохранился: %v", err)
	}

	s.Remove(name)
	if _, err := os.Stat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("файл не удалился: %v", err)
	}
}

func TestSaveRejectsNonImages(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, content := range [][]byte{[]byte("<script>alert(1)</script>"), {}} {
		if _, err := s.Save(fileHeader(t, "evil.png", content)); !errors.Is(err, ErrBadImage) {
			t.Errorf("ожидали ErrBadImage для %q, получили %v", content, err)
		}
	}
}

func TestHandler(t *testing.T) {
	dir := t.TempDir()
	s, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "a.png"), pngPixel, 0o644)

	tests := []struct {
		path   string
		status int
	}{
		{URLPrefix + "a.png", http.StatusOK},
		{URLPrefix, http.StatusNotFound}, // список файлов не показываем
		{URLPrefix + "missing.png", http.StatusNotFound},
	}
	for _, tt := range tests {
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tt.path, nil))
		if rec.Code != tt.status {
			t.Errorf("%s: статус %d, ожидали %d", tt.path, rec.Code, tt.status)
		}
		if tt.status == http.StatusOK && rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: нет заголовка nosniff", tt.path)
		}
	}
}
