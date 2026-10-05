package server

import (
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ncmapls/PetWeb/internal/attach"
	"github.com/ncmapls/PetWeb/internal/giphy"
	"github.com/ncmapls/PetWeb/internal/media"
	"github.com/ncmapls/PetWeb/internal/pow"
	"github.com/ncmapls/PetWeb/internal/storage"
	"github.com/ncmapls/PetWeb/internal/view"
	"github.com/ncmapls/PetWeb/web"
)

// pngPixel — минимальная корректная PNG-картинка 1×1.
var pngPixel = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89" +
	"\x00\x00\x00\rIDATx\x9cc\xf8\x0f\x00\x00\x01\x01\x00\x05\x18\xd8N\x00\x00\x00\x00IEND\xaeB`\x82")

// newTestApp собирает приложение со всеми частями: база и файлы —
// во временной папке теста. Поиск GIF выключен (нет ключа).
func newTestApp(t *testing.T) *Server {
	t.Helper()
	gifs, err := giphy.New("", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	return newTestAppWith(t, gifs, Options{})
}

// newTestAppWith — то же, но с заданным клиентом GIPHY (например,
// направленным на поддельный сервер) и настройками.
func newTestAppWith(t *testing.T, gifs *giphy.Client, opts Options) *Server {
	t.Helper()
	dir := t.TempDir()
	store, err := storage.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	images, err := media.New(filepath.Join(dir, "uploads"))
	if err != nil {
		t.Fatal(err)
	}
	views, err := view.New(web.Templates)
	if err != nil {
		t.Fatal(err)
	}
	files, err := attach.New(filepath.Join(dir, "files"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	app, err := New(store, images, files, gifs, views, web.Static, opts)
	if err != nil {
		t.Fatal(err)
	}
	return app
}

// newTestServer поднимает настоящий HTTP-сервер с приложением.
func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	return startServer(t, newTestApp(t))
}

// startServer поднимает HTTP-сервер с готовым приложением (например,
// с ужесточёнными для теста ограничениями).
func startServer(t *testing.T, app *Server) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(app.Handler())
	t.Cleanup(func() {
		app.Close() // завершаем потоки /events, иначе ts.Close будет их ждать
		ts.Close()
	})
	return ts
}

// client — «браузер» для тестов: хранит cookie и не ходит по редиректам
// сам, чтобы тест мог проверить, куда именно его отправили.
// ip — с какого адреса он «приходит» (заголовок X-Real-IP; сервер
// верит ему, только если так настроен — см. Options.RealIPHeader).
type client struct {
	t    *testing.T
	base string
	http *http.Client
	ip   string
}

func newClient(t *testing.T, ts *httptest.Server) *client {
	jar, _ := cookiejar.New(nil)
	return &client{t: t, base: ts.URL, http: &http.Client{
		Jar:           jar,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// do выполняет запрос и возвращает статус, адрес редиректа и тело ответа.
func (c *client) do(req *http.Request) (status int, location, body string) {
	c.t.Helper()
	if c.ip != "" {
		req.Header.Set("X-Real-IP", c.ip)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header.Get("Location"), string(b)
}

func (c *client) get(path string) (int, string, string) {
	req, _ := http.NewRequest(http.MethodGet, c.base+path, nil)
	return c.do(req)
}

// postForm отправляет обычную форму (как форма входа/регистрации).
func (c *client) postForm(path string, form url.Values) (int, string, string) {
	req, _ := http.NewRequest(http.MethodPost, c.base+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return c.do(req)
}

// human берёт задачку для формы form ("login" или "register") и решает
// её — так же, как это делает браузер (static/js/pow.js). Возвращает
// поля, которые нужно отправить вместе с формой.
func (c *client) human(form string) url.Values {
	c.t.Helper()
	_, _, body := c.get("/challenge?for=" + form)
	var ch pow.Challenge
	if err := json.Unmarshal([]byte(body), &ch); err != nil || ch.Token == "" {
		c.t.Fatalf("задачка для %s: %v: %s", form, err, body)
	}
	return url.Values{"challenge": {ch.Token}, "pow": {pow.Solve(ch)}}
}

// postHuman отправляет форму входа или регистрации, как браузер:
// вместе с решённой задачкой. form — "login" или "register".
func (c *client) postHuman(form string, values url.Values) (int, string, string) {
	c.t.Helper()
	maps.Copy(values, c.human(form))
	return c.postForm("/"+form, values)
}

// postMultipart отправляет форму с файлами (как форма профиля).
func (c *client) postMultipart(path string, fields map[string]string, files map[string][]byte) (int, string, string) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		mw.WriteField(k, v)
	}
	for field, content := range files {
		fw, _ := mw.CreateFormFile(field, field+".bin")
		fw.Write(content)
	}
	mw.Close()
	req, _ := http.NewRequest(http.MethodPost, c.base+path, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return c.do(req)
}

// expectRedirect проверяет, что ответ — редирект на want.
func expectRedirect(t *testing.T, step string, status int, location, want string) {
	t.Helper()
	if status != http.StatusSeeOther || location != want {
		t.Fatalf("%s: ожидали редирект на %s, получили %d → %q", step, want, status, location)
	}
}

// register регистрирует пользователя и заполняет ему профиль:
// тег tag и никнейм «Пользователь <tag>».
func register(t *testing.T, ts *httptest.Server, login, tag string) *client {
	t.Helper()
	c := newClient(t, ts)
	st, loc, _ := c.postHuman("register", url.Values{"login": {login}, "password": {"secret1"}, "password_confirm": {"secret1"}})
	expectRedirect(t, "регистрация "+login, st, loc, "/setup")
	st, loc, _ = c.postMultipart("/setup", map[string]string{"nickname": "Пользователь " + tag, "tag": tag, "about": "Привет!"}, nil)
	expectRedirect(t, "профиль "+login, st, loc, "/u/"+tag)
	return c
}

// TestUserJourney проходит основной путь пользователя от регистрации
// до поиска и работы с фотографиями.
func TestUserJourney(t *testing.T) {
	ts := newTestServer(t)
	alice := newClient(t, ts)

	st, loc, _ := alice.get("/")
	expectRedirect(t, "главная без входа", st, loc, "/login")

	st, loc, _ = alice.postHuman("register", url.Values{"login": {"alice"}, "password": {"secret1"}, "password_confirm": {"secret1"}})
	expectRedirect(t, "регистрация", st, loc, "/setup")

	st, loc, _ = alice.get("/")
	expectRedirect(t, "главная без профиля", st, loc, "/setup")

	st, _, body := alice.postMultipart("/setup", map[string]string{"nickname": "Алиса", "tag": "1bad"}, nil)
	if st != http.StatusUnprocessableEntity || !strings.Contains(body, "Тег") {
		t.Fatalf("плохой тег: статус %d", st)
	}

	st, loc, _ = alice.postMultipart("/setup", map[string]string{"nickname": " Алиса  Вондерленд ", "tag": "@Alice_W", "birth_date": "2000-03-12"}, nil)
	expectRedirect(t, "заполнение профиля", st, loc, "/u/Alice_W")

	st, _, body = alice.get("/u/alice_w")
	if st != http.StatusOK || !strings.Contains(body, "12 марта 2000") || !strings.Contains(body, "Алиса Вондерленд") || !strings.Contains(body, "@Alice_W") {
		t.Fatalf("страница профиля: статус %d", st)
	}

	// Второй пользователь находит первого через поиск по тегу...
	bob := register(t, ts, "bob", "bob")
	_, _, body = bob.get("/api/search?q=@ali")
	var results []searchResult
	if err := json.Unmarshal([]byte(body), &results); err != nil || len(results) != 1 ||
		results[0].Tag != "Alice_W" || results[0].Nickname != "Алиса Вондерленд" {
		t.Fatalf("поиск: %s (%v)", body, err)
	}
	// ...а по никнейму — нет: это просто имя для показа.
	if _, _, body = bob.get("/api/search?q=" + url.QueryEscape("Алиса")); body != "[]\n" {
		t.Errorf("поиск по никнейму должен быть пустым, получили %s", body)
	}

	// Занятый тег: другой регистр не помогает.
	st, _, body = bob.postMultipart("/settings", map[string]string{"nickname": "Боб", "tag": "ALICE_W"}, nil)
	if st != http.StatusUnprocessableEntity || !strings.Contains(body, "уже занят") {
		t.Fatalf("занятый тег: статус %d", st)
	}
	// А такой же никнейм, как у Алисы, — можно.
	st, loc, _ = bob.postMultipart("/settings", map[string]string{"nickname": "Алиса Вондерленд", "tag": "bob"}, nil)
	expectRedirect(t, "одинаковый никнейм", st, loc, "/u/bob")

	// Картинка сохраняется, а не-картинка отклоняется.
	st, loc, _ = alice.postMultipart("/photos", nil, map[string][]byte{"photos": pngPixel})
	expectRedirect(t, "загрузка фото", st, loc, "/u/Alice_W")
	st, loc, _ = alice.postMultipart("/photos", nil, map[string][]byte{"photos": []byte("не картинка")})
	expectRedirect(t, "загрузка не-картинки", st, loc, "/u/Alice_W")

	// Ошибка показывается один раз (flash-сообщение), фото — в галерее.
	_, _, body = alice.get("/u/Alice_W")
	if !strings.Contains(body, "Не загружено файлов: 1") {
		t.Error("нет сообщения об ошибке загрузки")
	}
	if !strings.Contains(body, "/photos/1/delete") {
		t.Fatal("загруженного фото нет в галерее")
	}
	if _, _, body = alice.get("/u/Alice_W"); strings.Contains(body, "Не загружено файлов") {
		t.Error("сообщение об ошибке показалось повторно")
	}

	// Чужое фото удалить нельзя, своё — можно.
	if st, _, _ = bob.postForm("/photos/1/delete", nil); st != http.StatusNotFound {
		t.Errorf("удаление чужого фото: статус %d, ожидали 404", st)
	}
	st, loc, _ = alice.postForm("/photos/1/delete", nil)
	expectRedirect(t, "удаление своего фото", st, loc, "/u/Alice_W")
	if _, _, body = alice.get("/u/Alice_W"); strings.Contains(body, "/photos/1/delete") {
		t.Error("фото не удалилось")
	}

	// После выхода закрытые страницы снова недоступны.
	st, loc, _ = alice.postForm("/logout", nil)
	expectRedirect(t, "выход", st, loc, "/login")
	st, loc, _ = alice.get("/u/bob")
	expectRedirect(t, "профиль после выхода", st, loc, "/login")
}

// TestLogin проверяет вход с верным и неверным паролем.
func TestLogin(t *testing.T) {
	ts := newTestServer(t)
	register(t, ts, "alice", "alice")

	c := newClient(t, ts)
	if st, _, body := c.postHuman("login", url.Values{"login": {"alice"}, "password": {"wrong"}}); st != http.StatusUnauthorized || !strings.Contains(body, "Неверный логин или пароль") {
		t.Errorf("неверный пароль: статус %d", st)
	}
	if st, _, _ := c.postHuman("login", url.Values{"login": {"nobody"}, "password": {"secret1"}}); st != http.StatusUnauthorized {
		t.Errorf("несуществующий логин: статус %d", st)
	}
	st, loc, _ := c.postHuman("login", url.Values{"login": {"ALICE"}, "password": {"secret1"}})
	expectRedirect(t, "вход", st, loc, "/")
}

// TestStaticContentTypes проверяет, что CSS и JS отдаются с верными
// MIME-типами — иначе браузер не применит стили и не запустит модули.
func TestStaticContentTypes(t *testing.T) {
	ts := newTestServer(t)
	c := newClient(t, ts)
	for path, want := range map[string]string{
		"/static/js/main.js":     "text/javascript",
		"/static/css/themes.css": "text/css",
	} {
		resp, err := c.http.Get(c.base + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), want) {
			t.Errorf("%s: статус %d, Content-Type %q", path, resp.StatusCode, resp.Header.Get("Content-Type"))
		}
	}
}
