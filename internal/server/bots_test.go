package server

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/ncmapls/PetWeb/internal/giphy"
	"github.com/ncmapls/PetWeb/internal/pow"
	"github.com/ncmapls/PetWeb/internal/ratelimit"
)

// newProxyServer — сервер «за прокси»: он верит заголовку X-Real-IP,
// и тест может притвориться клиентами с разных адресов (см. clientAt).
func newProxyServer(t *testing.T) (*Server, *httptest.Server) {
	t.Helper()
	gifs, err := giphy.New("", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	app := newTestAppWith(t, gifs, Options{RealIPHeader: "X-Real-IP"})
	return app, startServer(t, app)
}

// clientAt — «браузер», который приходит с адреса ip.
func clientAt(t *testing.T, ts *httptest.Server, ip string) *client {
	c := newClient(t, ts)
	c.ip = ip
	return c
}

// credentials — поля формы регистрации.
func credentials(login string) url.Values {
	return url.Values{"login": {login}, "password": {"secret1"}, "password_confirm": {"secret1"}}
}

// with добавляет к форме поля extra (например, решённую задачку).
func with(form, extra url.Values) url.Values {
	maps.Copy(form, extra)
	return form
}

func TestChallenge(t *testing.T) {
	ts := newTestServer(t)
	c := newClient(t, ts)

	if st, _, _ := c.get("/challenge?for=hack"); st != http.StatusBadRequest {
		t.Errorf("задачка для неизвестной формы: статус %d", st)
	}
	_, _, body := c.get("/challenge?for=register")
	var ch pow.Challenge
	if err := json.Unmarshal([]byte(body), &ch); err != nil || ch.Bits != powBits[formRegister] || len(ch.Nonce) != 32 ||
		!strings.HasPrefix(ch.Token, "register.") {
		t.Fatalf("задачка: %s (%v)", body, err)
	}
}

func TestBotChecks(t *testing.T) {
	app := newTestApp(t)
	ts := startServer(t, app)
	c := newClient(t, ts)

	// Форма без решения — так её отправит браузер с выключенным JS или скрипт.
	st, _, body := c.postForm("/register", credentials("bot1"))
	if st != http.StatusBadRequest || !strings.Contains(body, "JavaScript") {
		t.Errorf("без задачки: статус %d", st)
	}
	// Ловушка: человек её не видит, а бот заполняет.
	trap := credentials("bot2")
	trap.Set(honeypotField, "https://spam.example")
	if st, _, body = c.postHuman("register", trap); st != http.StatusBadRequest || !strings.Contains(body, "не робот") {
		t.Errorf("заполненная ловушка: статус %d", st)
	}
	// Решение задачки для входа не подходит к регистрации.
	if st, _, _ = c.postForm("/register", with(credentials("bot3"), c.human("login"))); st != http.StatusBadRequest {
		t.Errorf("задачка от другой формы: статус %d", st)
	}

	// Честная регистрация проходит, а то же решение второй раз — нет.
	solved := c.human("register")
	st, loc, _ := c.postForm("/register", with(credentials("alice"), solved))
	expectRedirect(t, "регистрация с решённой задачкой", st, loc, "/setup")
	if st, _, body = newClient(t, ts).postForm("/register", with(credentials("bot4"), solved)); st != http.StatusBadRequest ||
		!strings.Contains(body, "ещё раз") {
		t.Errorf("повтор решения: статус %d", st)
	}

	// Ни один бот так и не зарегистрировался.
	for _, login := range []string{"bot1", "bot2", "bot3", "bot4"} {
		if _, _, err := app.store.CredentialsByLogin(login); err == nil {
			t.Errorf("аккаунт %s не должен был появиться", login)
		}
	}
}

func TestLoginBruteForce(t *testing.T) {
	_, ts := newProxyServer(t)
	owner := clientAt(t, ts, "10.0.0.1")
	st, loc, _ := owner.postHuman("register", credentials("alice"))
	expectRedirect(t, "регистрация", st, loc, "/setup")
	owner.postForm("/logout", nil)

	// Бот перебирает пароли к alice — каждый раз с нового адреса,
	// чтобы обойти ограничение по IP. 10 ошибок разрешены...
	for i := range 10 {
		bot := clientAt(t, ts, fmt.Sprintf("10.1.0.%d", i))
		if st, _, _ := bot.postHuman("login", url.Values{"login": {"alice"}, "password": {fmt.Sprintf("guess%d", i)}}); st != http.StatusUnauthorized {
			t.Fatalf("попытка %d: статус %d", i+1, st)
		}
	}
	// ...а дальше аккаунт для незнакомых браузеров закрыт — даже с верным паролем.
	stranger := clientAt(t, ts, "10.2.0.1")
	st, _, body := stranger.postHuman("login", url.Values{"login": {"alice"}, "password": {"secret1"}})
	if st != http.StatusTooManyRequests || !strings.Contains(body, "неудачных попыток входа в этот аккаунт") {
		t.Fatalf("11-я попытка: статус %d", st)
	}

	// Хозяин входит со своего браузера: он уже входил с него (cookie
	// petweb_device), поэтому чужие ошибки ему не мешают.
	st, loc, _ = owner.postHuman("login", url.Values{"login": {"alice"}, "password": {"secret1"}})
	expectRedirect(t, "вход хозяина", st, loc, "/")

	// Подделать такую cookie для чужого аккаунта нельзя.
	faker := clientAt(t, ts, "10.3.0.1")
	u, _ := url.Parse(ts.URL + "/login")
	faker.http.Jar.SetCookies(u, []*http.Cookie{{Name: deviceCookie, Value: "1.fake-signature", Path: "/login"}})
	if st, _, _ := faker.postHuman("login", url.Values{"login": {"alice"}, "password": {"secret1"}}); st != http.StatusTooManyRequests {
		t.Errorf("поддельная cookie устройства: статус %d", st)
	}

	// Для несуществующего логина ответы те же — по ним не понять, есть ли логин.
	for i := range 11 {
		bot := clientAt(t, ts, fmt.Sprintf("10.4.0.%d", i))
		st, _, _ = bot.postHuman("login", url.Values{"login": {"ghost"}, "password": {"x"}})
		if want := map[bool]int{true: http.StatusUnauthorized, false: http.StatusTooManyRequests}[i < 10]; st != want {
			t.Fatalf("несуществующий логин, попытка %d: статус %d, ожидали %d", i+1, st, want)
		}
	}
}

func TestLoginLimitPerIP(t *testing.T) {
	_, ts := newProxyServer(t)
	bot := clientAt(t, ts, "10.0.0.1")
	// Разные логины, чтобы не сработала блокировка аккаунта: 10 попыток
	// с одного адреса разрешены, 11-я — нет.
	for i := range 10 {
		if st, _, _ := bot.postHuman("login", url.Values{"login": {fmt.Sprintf("user%d", i)}, "password": {"x"}}); st != http.StatusUnauthorized {
			t.Fatalf("попытка %d: статус %d", i+1, st)
		}
	}
	form := with(url.Values{"login": {"user99"}, "password": {"x"}}, bot.human("login"))
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Real-IP", bot.ip)
	resp, err := bot.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("Retry-After") == "" {
		t.Errorf("11-я попытка с одного адреса: статус %d, Retry-After %q", resp.StatusCode, resp.Header.Get("Retry-After"))
	}
	// С другого адреса — можно.
	other := clientAt(t, ts, "10.0.0.2")
	if st, _, _ := other.postHuman("login", url.Values{"login": {"user1"}, "password": {"x"}}); st != http.StatusUnauthorized {
		t.Errorf("с другого адреса: статус %d", st)
	}
}

func TestRegisterLimit(t *testing.T) {
	app, ts := newProxyServer(t)
	app.limits.register = ratelimit.Every(time.Hour, 2) // для теста — 2 регистрации с адреса

	for i := range 2 {
		c := clientAt(t, ts, "10.0.0.1")
		st, loc, _ := c.postHuman("register", credentials(fmt.Sprintf("user%d", i)))
		expectRedirect(t, "регистрация", st, loc, "/setup")
	}
	c := clientAt(t, ts, "10.0.0.1")
	if st, _, body := c.postHuman("register", credentials("user2")); st != http.StatusTooManyRequests ||
		!strings.Contains(body, "Слишком много регистраций с вашего адреса. Попробуйте через") {
		t.Errorf("третья регистрация с адреса: статус %d", st)
	}
	// Ошибка в форме проверяется раньше лимита — её человек видит сразу.
	if st, _, _ := c.postHuman("register", url.Values{"login": {"x"}, "password": {"1"}}); st != http.StatusUnprocessableEntity {
		t.Errorf("ошибка в форме: статус %d", st)
	}
	other := clientAt(t, ts, "10.0.0.2")
	st, loc, _ := other.postHuman("register", credentials("user3"))
	expectRedirect(t, "регистрация с другого адреса", st, loc, "/setup")
}
