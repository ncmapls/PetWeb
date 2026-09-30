package view

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ncmapls/PetWeb/internal/model"
	"github.com/ncmapls/PetWeb/web"
)

// TestAllPagesRender отрисовывает каждую страницу с тестовыми данными.
// Ошибки в шаблонах (опечатка в имени поля, несуществующий блок)
// обнаруживаются только при отрисовке — этот тест ловит их заранее.
func TestAllPagesRender(t *testing.T) {
	r, err := New(web.Templates)
	if err != nil {
		t.Fatal(err)
	}
	me := &model.User{ID: 1, Login: "alice", Nickname: "alice", Avatar: "a.png", About: "Привет", BirthDate: "2000-03-12"}
	data := &Page{
		Me:      me,
		Profile: me,
		Photos:  []model.Photo{{ID: 1, UserID: 1, Filename: "p.png"}},
		IsOwn:   true,
		Error:   "Тестовая ошибка",
	}
	for _, page := range pages {
		rec := httptest.NewRecorder()
		if err := r.Render(rec, http.StatusOK, page, data); err != nil {
			t.Errorf("%s: %v", page, err)
			continue
		}
		if !strings.Contains(rec.Body.String(), "</html>") {
			t.Errorf("%s: страница отрисовалась не полностью", page)
		}
	}
}

func TestRenderUnknownPage(t *testing.T) {
	r, err := New(web.Templates)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Render(httptest.NewRecorder(), http.StatusOK, "nope.html", &Page{}); err == nil {
		t.Error("ожидали ошибку для несуществующей страницы")
	}
}

func TestRuYears(t *testing.T) {
	cases := map[int]string{0: "лет", 1: "год", 2: "года", 4: "года", 5: "лет", 11: "лет", 14: "лет", 21: "год", 22: "года", 111: "лет", 101: "год"}
	for n, want := range cases {
		if got := ruYears(n); got != want {
			t.Errorf("ruYears(%d) = %q, ожидали %q", n, got, want)
		}
	}
}

func TestBirthday(t *testing.T) {
	now := time.Date(2026, 3, 11, 0, 0, 0, 0, time.UTC)
	if got, want := birthday("2000-03-12", now), "12 марта 2000 (25 лет)"; got != want {
		t.Errorf("за день до дня рождения: %q, ожидали %q", got, want)
	}
	now = now.AddDate(0, 0, 1)
	if got, want := birthday("2000-03-12", now), "12 марта 2000 (26 лет)"; got != want {
		t.Errorf("в день рождения: %q, ожидали %q", got, want)
	}
	if got := birthday("", now); got != "" {
		t.Errorf("пустая дата: %q", got)
	}
}

func TestInitial(t *testing.T) {
	cases := map[string]string{"alice": "A", "ёжик": "Ё", "": "?"}
	for in, want := range cases {
		if got := initial(in); got != want {
			t.Errorf("initial(%q) = %q, ожидали %q", in, got, want)
		}
	}
}
