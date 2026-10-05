package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/ncmapls/PetWeb/internal/ratelimit"
)

func TestClientIP(t *testing.T) {
	direct := &Server{}
	proxied := &Server{realIPHeader: "X-Forwarded-For"}
	cases := []struct {
		name           string
		s              *Server
		remote, header string
		want           string
	}{
		{"обычный IPv4", direct, "1.2.3.4:5678", "", "1.2.3.4"},
		{"без настройки заголовку не верим", direct, "1.2.3.4:5678", "9.9.9.9", "1.2.3.4"},
		{"IPv6 считается подсетью /64", direct, "[2001:db8:1:2:3:4:5:6]:443", "", "2001:db8:1:2::/64"},
		{"IPv4 внутри IPv6", direct, "[::ffff:1.2.3.4]:80", "", "1.2.3.4"},
		{"за прокси", proxied, "10.0.0.1:80", "5.6.7.8", "5.6.7.8"},
		{"верим адресу от ближайшего прокси", proxied, "10.0.0.1:80", "6.6.6.6, 5.6.7.8", "5.6.7.8"},
		{"заголовка нет", proxied, "10.0.0.1:80", "", "10.0.0.1"},
	}
	for _, c := range cases {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = c.remote
		if c.header != "" {
			r.Header.Set("X-Forwarded-For", c.header)
		}
		if got := c.s.clientIP(r); got != c.want {
			t.Errorf("%s: %q, ожидали %q", c.name, got, c.want)
		}
	}
}

func TestWaitText(t *testing.T) {
	cases := map[time.Duration]string{
		100 * time.Millisecond:  "через 1 секунду",
		2 * time.Second:         "через 2 секунды",
		5500 * time.Millisecond: "через 6 секунд",
		90 * time.Second:        "через 2 минуты",
		21 * time.Minute:        "через 21 минуту",
		11 * time.Minute:        "через 11 минут",
		time.Hour + time.Second: "через 2 часа",
		5 * time.Hour:           "через 5 часов",
	}
	for d, want := range cases {
		if got := waitText(d); got != want {
			t.Errorf("waitText(%s) = %q, ожидали %q", d, got, want)
		}
	}
}

func TestStatusWriter(t *testing.T) {
	rec := httptest.NewRecorder()
	sw := &statusWriter{ResponseWriter: rec}
	sw.Write([]byte("привет"))
	if sw.status() != http.StatusOK {
		t.Errorf("Write без WriteHeader: код %d", sw.status())
	}
	// Flush должен доходить до настоящего ResponseWriter (нужно для /events).
	if err := http.NewResponseController(sw).Flush(); err != nil || !rec.Flushed {
		t.Errorf("Flush через обёртку: %v", err)
	}

	sw = &statusWriter{ResponseWriter: httptest.NewRecorder()}
	sw.WriteHeader(http.StatusTooManyRequests)
	if sw.status() != http.StatusTooManyRequests {
		t.Errorf("код %d, ожидали 429", sw.status())
	}
}

func TestRequestLimit(t *testing.T) {
	app := newTestApp(t)
	app.limits.requests = ratelimit.Every(time.Hour, 3) // для теста — 3 запроса с адреса
	c := newClient(t, startServer(t, app))

	for range 5 { // CSS и JS не считаются
		if st, _, _ := c.get("/static/css/base.css"); st != http.StatusOK {
			t.Fatalf("статика: статус %d", st)
		}
	}
	for range 3 {
		if st, _, _ := c.get("/login"); st != http.StatusOK {
			t.Fatalf("страница входа: статус %d", st)
		}
	}
	if st, _, body := c.get("/login"); st != http.StatusTooManyRequests || !strings.Contains(body, "Слишком много запросов") {
		t.Errorf("четвёртый запрос: статус %d, %q", st, body)
	}
}

func TestMessageLimit(t *testing.T) {
	app := newTestApp(t)
	app.limits.messages = ratelimit.Every(time.Hour, 3) // для теста — 3 сообщения
	ts := startServer(t, app)
	alice := register(t, ts, "alice", "alice")
	bob := register(t, ts, "bob", "bob")

	for range 3 {
		alice.sendOK("bob", map[string]string{"text": "привет"}, "", nil)
	}
	if st, resp := alice.send("bob", map[string]string{"text": "спам"}, "", nil); st != http.StatusTooManyRequests ||
		!strings.Contains(resp.Error, "слишком часто") {
		t.Errorf("четвёртое сообщение: статус %d, %q", st, resp.Error)
	}
	// Без JS — редирект в чат и сообщение об ошибке на странице.
	st, loc, _ := alice.postMultipart("/chat/bob/messages", map[string]string{"text": "спам"}, nil)
	expectRedirect(t, "сообщение без JS", st, loc, "/chat/bob")
	if _, _, body := alice.get("/chat/bob"); !strings.Contains(body, "слишком часто") || strings.Contains(body, "спам") {
		t.Error("в чате нет ошибки или лишнее сообщение всё-таки ушло")
	}
	// У Боба свой лимит.
	bob.sendOK("alice", map[string]string{"text": "и тебе привет"}, "", nil)
}

func TestNewChatsLimit(t *testing.T) {
	app := newTestApp(t)
	app.limits.newChats = ratelimit.Every(time.Hour, 1) // для теста — 1 новый чат
	ts := startServer(t, app)
	alice := register(t, ts, "alice", "alice")
	register(t, ts, "bob", "bob")
	carol := register(t, ts, "carol", "carol")

	alice.sendOK("bob", map[string]string{"text": "привет"}, "", nil) // новый чат
	alice.sendOK("bob", map[string]string{"text": "как дела?"}, "", nil)
	if st, resp := alice.send("carol", map[string]string{"text": "купи слона"}, "", nil); st != http.StatusTooManyRequests ||
		!strings.Contains(resp.Error, "новых чатов") {
		t.Errorf("второй новый чат: статус %d, %q", st, resp.Error)
	}
	// Кэрол написала первой — теперь чат есть, и Алиса может ответить.
	carol.sendOK("alice", map[string]string{"text": "привет, Алиса"}, "", nil)
	alice.sendOK("carol", map[string]string{"text": "привет!"}, "", nil)
}

func TestUploadLimit(t *testing.T) {
	app := newTestApp(t)
	app.limits.upload = ratelimit.New(1, 10000) // для теста — 10 000 байт
	ts := startServer(t, app)
	alice := register(t, ts, "alice", "alice")
	register(t, ts, "bob", "bob")

	alice.sendOK("bob", nil, "first.bin", bytes.Repeat([]byte("a"), 8000))
	if st, resp := alice.send("bob", nil, "second.bin", bytes.Repeat([]byte("b"), 4000)); st != http.StatusTooManyRequests ||
		!strings.Contains(resp.Error, "слишком много файлов") {
		t.Errorf("второй файл: статус %d, %q", st, resp.Error)
	}
	if _, _, body := alice.get("/chat/bob"); strings.Contains(body, "second.bin") {
		t.Error("файл сверх лимита попал в чат")
	}
	// Фото профиля и стикеры считаются в тот же лимит.
	st, loc, _ := alice.postMultipart("/photos", nil, map[string][]byte{"photos": bytes.Repeat([]byte("c"), 4000)})
	expectRedirect(t, "фото сверх лимита", st, loc, "/u/alice")
	if _, _, body := alice.get("/u/alice"); !strings.Contains(body, "слишком много файлов") {
		t.Error("на странице профиля нет сообщения о лимите")
	}
	if st, _ := alice.uploadSticker(bytes.Repeat([]byte("d"), 4000)); st != http.StatusTooManyRequests {
		t.Errorf("стикер сверх лимита: статус %d", st)
	}
}

func TestSearchLimit(t *testing.T) {
	app := newTestApp(t)
	app.limits.search = ratelimit.Every(time.Hour, 2) // для теста — 2 поиска
	ts := startServer(t, app)
	alice := register(t, ts, "alice", "alice")

	for range 2 {
		if st, _, _ := alice.get("/api/search?q=bo"); st != http.StatusOK {
			t.Fatalf("поиск: статус %d", st)
		}
	}
	if st, _, body := alice.get("/api/search?q=bo"); st != http.StatusTooManyRequests || !strings.Contains(body, "поисковых запросов") {
		t.Errorf("третий поиск: статус %d, %s", st, body)
	}
}

func TestGifLimits(t *testing.T) {
	gifs, _ := fakeGiphyServer(t, 1) // GIPHY разрешает 1 запрос в час на весь сайт
	app := newTestAppWith(t, gifs, Options{})
	app.limits.gifs = ratelimit.Every(time.Hour, 3) // и 3 поиска подряд одному человеку
	ts := startServer(t, app)
	alice := register(t, ts, "alice", "alice")
	register(t, ts, "bob", "bob")

	search := func(q string) (int, string) {
		st, _, body := alice.get("/api/gifs?q=" + url.QueryEscape(q))
		return st, body
	}
	if st, body := search("кот"); st != http.StatusOK { // единственный запрос к GIPHY
		t.Fatalf("первый поиск: статус %d, %s", st, body)
	}
	if st, _ := search("КОТ"); st != http.StatusOK { // тот же запрос — из кэша
		t.Errorf("повтор запроса из кэша: статус %d", st)
	}
	if st, body := search("пёс"); st != http.StatusTooManyRequests || !strings.Contains(body, "GIPHY на этот час закончились") {
		t.Errorf("запросы к GIPHY закончились: статус %d, %s", st, body)
	}
	if st, body := search("кот"); st != http.StatusTooManyRequests || !strings.Contains(body, "поисков GIF подряд") {
		t.Errorf("личный лимит поиска: статус %d, %s", st, body)
	}

	// Найденную гифку можно отправить: адрес её файла уже известен из поиска.
	alice.sendOK("bob", map[string]string{"kind": "gif", "giphy": "abc"}, "", nil)
	// А для незнакомой нужен ещё запрос к GIPHY — лимит исчерпан.
	if st, resp := alice.send("bob", map[string]string{"kind": "gif", "giphy": "zzz"}, "", nil); st != http.StatusTooManyRequests ||
		!strings.Contains(resp.Error, "GIPHY") {
		t.Errorf("гифка сверх лимита GIPHY: статус %d, %q", st, resp.Error)
	}
}

func TestTabsLimit(t *testing.T) {
	ts := newTestServer(t)
	alice := register(t, ts, "alice", "alice")
	for range maxTabs {
		alice.listen()
	}
	resp, err := alice.http.Get(ts.URL + "/events")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Errorf("вкладка №%d: статус %d, ожидали 429", maxTabs+1, resp.StatusCode)
	}
}
