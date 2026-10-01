package giphy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// fakeGiphy поднимает поддельный GIPHY API. mediaHost — откуда, по его
// словам, качать видео ("" — с него же самого).
func fakeGiphy(t *testing.T, mediaHost string) (*httptest.Server, *[]string) {
	t.Helper()
	var requests []string // какие запросы пришли (без ключа), для проверок
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/media/abc.mp4" && q.Get("api_key") != "secret-key" {
			http.Error(w, `{"message":"Invalid authentication credentials"}`, http.StatusUnauthorized)
			return
		}
		requests = append(requests, r.URL.Path+"?q="+q.Get("q"))
		host := mediaHost
		if host == "" {
			host = srv.URL
		}
		switch r.URL.Path {
		case "/v1/gifs/trending", "/v1/gifs/search":
			fmt.Fprint(w, `{"data":[
				{"id":"abc","title":"Кот","images":{"fixed_width":{"url":"https://media.giphy.com/a.gif","webp":"https://media.giphy.com/a.webp","width":"200","height":"150"}}},
				{"id":"def","title":"Без webp","images":{"fixed_width":{"url":"https://media.giphy.com/d.gif","width":"200","height":"100"}}},
				{"id":"../bad","title":"Плохой id","images":{"fixed_width":{"url":"https://media.giphy.com/x.gif"}}}
			],"pagination":{"count":3},"meta":{"status":200}}`)
		case "/v1/gifs/abc":
			fmt.Fprintf(w, `{"data":{"id":"abc","images":{
				"original":{"url":"%[1]s/media/abc.gif","mp4":"%[1]s/media/abc.mp4","mp4_size":"1000"},
				"fixed_width":{"mp4":"%[1]s/media/small.mp4"}}}}`, host)
		case "/media/abc.mp4":
			fmt.Fprint(w, "MP4-DATA")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &requests
}

func newClient(t *testing.T, key, base string) *Client {
	t.Helper()
	c, err := New(key, base)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestSearch(t *testing.T) {
	srv, requests := fakeGiphy(t, "")
	c := newClient(t, "secret-key", srv.URL+"/v1")

	gifs, err := c.Search(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	// Плохой id отброшен, у второй гифки превью — .gif, раз нет webp.
	if len(gifs) != 2 || gifs[0].Preview != "https://media.giphy.com/a.webp" || gifs[0].Width != 200 ||
		gifs[1].Preview != "https://media.giphy.com/d.gif" {
		t.Fatalf("разбор ответа: %+v", gifs)
	}
	if _, err := c.Search(context.Background(), "котики"); err != nil {
		t.Fatal(err)
	}
	want := []string{"/v1/gifs/trending?q=", "/v1/gifs/search?q=котики"}
	if strings.Join(*requests, " ") != strings.Join(want, " ") {
		t.Errorf("запросы к GIPHY: %v, ожидали %v", *requests, want)
	}
}

func TestOpenDownloadsMP4(t *testing.T) {
	srv, _ := fakeGiphy(t, "")
	c := newClient(t, "secret-key", srv.URL+"/v1")

	body, err := c.Open(context.Background(), "abc")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(body)
	body.Close()
	if string(data) != "MP4-DATA" {
		t.Errorf("скачали %q", data)
	}

	for _, id := range []string{"nope", "../../etc"} {
		if _, err := c.Open(context.Background(), id); !errors.Is(err, ErrNotFound) {
			t.Errorf("Open(%q): ожидали ErrNotFound, получили %v", id, err)
		}
	}
}

func TestOpenRejectsForeignHosts(t *testing.T) {
	// API «подсовывает» адрес на постороннем сервере — качать нельзя.
	srv, _ := fakeGiphy(t, "https://evil.example.com")
	c := newClient(t, "secret-key", srv.URL+"/v1")
	if _, err := c.Open(context.Background(), "abc"); err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("ожидали отказ из-за чужого адреса, получили %v", err)
	}
}

func TestDisabledAndBadKey(t *testing.T) {
	off := newClient(t, "", "")
	if off.Enabled() {
		t.Error("без ключа поиск должен быть выключен")
	}
	if _, err := off.Search(context.Background(), "кот"); !errors.Is(err, ErrDisabled) {
		t.Errorf("Search без ключа: %v", err)
	}

	srv, _ := fakeGiphy(t, "")
	wrong := newClient(t, "wrong-key", srv.URL+"/v1")
	_, err := wrong.Search(context.Background(), "кот")
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Errorf("неверный ключ: ожидали ошибку 401, получили %v", err)
	}
}

func TestErrorsDoNotLeakKey(t *testing.T) {
	// Сервер, к которому нельзя подключиться: текст ошибки не должен
	// содержать адрес запроса вместе с ключом.
	c := newClient(t, "secret-key", "http://127.0.0.1:1/v1")
	_, err := c.Search(context.Background(), "кот")
	if err == nil || strings.Contains(err.Error(), "secret-key") {
		t.Errorf("ошибка не должна раскрывать ключ: %v", err)
	}
}

func TestTrusted(t *testing.T) {
	c := newClient(t, "k", "")
	cases := map[string]bool{
		"https://media2.giphy.com/media/x/giphy.mp4": true,
		"https://giphy.com/x.gif":                    true,
		"http://media.giphy.com/x.mp4":               false, // только HTTPS
		"https://giphy.com.evil.com/x.mp4":           false,
		"https://evilgiphy.com/x.mp4":                false,
	}
	for raw, want := range cases {
		u, _ := url.Parse(raw)
		if got := c.trusted(u); got != want {
			t.Errorf("trusted(%s) = %v, ожидали %v", raw, got, want)
		}
	}
}
