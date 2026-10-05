package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ncmapls/PetWeb/internal/giphy"
)

// gifPixel — крошечная гифка 1×1.
var gifPixel = []byte("GIF89a\x01\x00\x01\x00\x80\x00\x00\xff\xff\xff\x00\x00\x00!\xf9\x04\x01\x00\x00\x00\x00," +
	"\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x02D\x01\x00;")

// fakeMP4 — начало видео MP4: серверу хватает его, чтобы узнать формат.
var fakeMP4 = append([]byte("\x00\x00\x00\x18ftypisom\x00\x00\x02\x00isomiso2"), make([]byte, 64)...)

// picker — ответ /api/picker.
type picker struct {
	Packs []struct {
		ID       string
		Stickers []stickerJSON
	}
	Mine       []stickerJSON
	RecentGifs []recentGifJSON
	Giphy      bool
}

func (c *client) picker() picker {
	c.t.Helper()
	_, _, body := c.get("/api/picker")
	var p picker
	if err := json.Unmarshal([]byte(body), &p); err != nil {
		c.t.Fatalf("/api/picker: %v: %s", err, body)
	}
	return p
}

// uploadSticker загружает свой стикер и возвращает ответ сервера.
func (c *client) uploadSticker(content []byte) (int, stickerJSON) {
	c.t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("sticker", "sticker.png")
	fw.Write(content)
	mw.Close()
	req, _ := http.NewRequest(http.MethodPost, c.base+"/stickers", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	st, _, resp := c.do(req)
	var sticker stickerJSON
	json.Unmarshal([]byte(resp), &sticker)
	return st, sticker
}

func TestStickers(t *testing.T) {
	ts := newTestServer(t)
	alice := register(t, ts, "alice", "alice")
	bob := register(t, ts, "bob", "bob")

	// Встроенный стикер отправить может любой.
	_, html := alice.sendOK("bob", map[string]string{"kind": "sticker", "sticker": "cat/hello"}, "", nil)
	if !strings.Contains(html, `class="sticker"`) || !strings.Contains(html, "/static/stickers/cat/hello.svg") {
		t.Errorf("встроенный стикер: %s", html)
	}
	for _, bad := range []string{"cat/nope", "u/someone-else.png", ""} {
		if st, _ := alice.send("bob", map[string]string{"kind": "sticker", "sticker": bad}, "", nil); st != http.StatusUnprocessableEntity {
			t.Errorf("стикер %q: статус %d, ожидали 422", bad, st)
		}
	}

	// Свой стикер: загрузка, он в панели, его можно отправить.
	if st, _ := alice.uploadSticker([]byte("не картинка")); st != http.StatusUnprocessableEntity {
		t.Errorf("стикер из не-картинки: статус %d", st)
	}
	st, mine := alice.uploadSticker(pngPixel)
	if st != http.StatusOK || !strings.HasPrefix(mine.Ref, "u/") || mine.ID == 0 {
		t.Fatalf("загрузка стикера: статус %d, %+v", st, mine)
	}
	p := alice.picker()
	if len(p.Mine) != 1 || p.Mine[0].Ref != mine.Ref || len(p.Packs) == 0 || len(p.Packs[0].Stickers) != 12 || p.Giphy {
		t.Errorf("панель Алисы: %+v", p)
	}
	_, html = alice.sendOK("bob", map[string]string{"kind": "sticker", "sticker": mine.Ref}, "", nil)
	if !strings.Contains(html, `data-sticker="`+mine.Ref+`"`) {
		t.Errorf("свой стикер: %s", html)
	}

	// Боб не может отправить чужой стикер, пока не сохранит его к себе.
	if st, _ := bob.send("alice", map[string]string{"kind": "sticker", "sticker": mine.Ref}, "", nil); st != http.StatusUnprocessableEntity {
		t.Errorf("чужой стикер без сохранения: статус %d", st)
	}
	if st, _, _ := bob.postForm("/stickers/save", url.Values{"ref": {"u/no-such-file.png"}}); st != http.StatusNotFound {
		t.Errorf("сохранение несуществующего стикера: статус %d", st)
	}
	if st, _, body := bob.postForm("/stickers/save", url.Values{"ref": {mine.Ref}}); st != http.StatusOK {
		t.Fatalf("сохранение стикера: статус %d, %s", st, body)
	}
	bob.sendOK("alice", map[string]string{"kind": "sticker", "sticker": mine.Ref}, "", nil)

	// Удалить можно только свой стикер; в списке чатов — «Стикер».
	if st, _, _ := bob.postForm(fmt.Sprintf("/stickers/%d/delete", mine.ID), nil); st != http.StatusNotFound {
		t.Errorf("Боб удаляет стикер Алисы: статус %d", st)
	}
	if st, _, _ := alice.postForm(fmt.Sprintf("/stickers/%d/delete", mine.ID), nil); st != http.StatusNoContent {
		t.Errorf("удаление своего стикера: статус %d", st)
	}
	if p := alice.picker(); len(p.Mine) != 0 {
		t.Errorf("после удаления в наборе осталось %d", len(p.Mine))
	}
	var list struct{ HTML string }
	_, _, body := alice.get("/api/chats")
	json.Unmarshal([]byte(body), &list)
	if !strings.Contains(list.HTML, "Стикер") {
		t.Errorf("в списке чатов нет подписи «Стикер»: %s", list.HTML)
	}
}

// fakeGiphyServer — поддельный GIPHY: отдаёт одну гифку "abc" и считает,
// сколько раз её видео скачали. perHour — лимит запросов к нему в час
// (0 — как у бесплатного ключа).
func fakeGiphyServer(t *testing.T, perHour int) (*giphy.Client, *atomic.Int32) {
	t.Helper()
	var downloads atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/gifs/trending", "/v1/gifs/search":
			fmt.Fprintf(w, `{"data":[{"id":"abc","title":"Кот","images":{"original":{"mp4":"%s/media/abc.mp4","mp4_size":"100"},"fixed_width":{"url":"https://media.giphy.com/abc.gif","width":"200","height":"150"}}}]}`, srv.URL)
		case "/v1/gifs/abc":
			fmt.Fprintf(w, `{"data":{"id":"abc","images":{"original":{"mp4":"%s/media/abc.mp4","mp4_size":"100"}}}}`, srv.URL)
		case "/media/abc.mp4":
			downloads.Add(1)
			w.Write(fakeMP4)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	gifs, err := giphy.New("test-key", srv.URL+"/v1", perHour)
	if err != nil {
		t.Fatal(err)
	}
	return gifs, &downloads
}

func TestGifs(t *testing.T) {
	gifs, downloads := fakeGiphyServer(t, 0)
	ts := startServer(t, newTestAppWith(t, gifs, Options{}))
	alice := register(t, ts, "alice", "alice")
	bob := register(t, ts, "bob", "bob")
	carol := register(t, ts, "carol", "carol")

	// Поиск идёт через наш сервер — ключ GIPHY браузеру не нужен.
	var found struct {
		Enabled bool
		GIFs    []giphy.GIF
	}
	_, _, body := alice.get("/api/gifs?q=" + url.QueryEscape("кот"))
	if json.Unmarshal([]byte(body), &found); !found.Enabled || len(found.GIFs) != 1 || found.GIFs[0].ID != "abc" {
		t.Fatalf("поиск GIF: %s", body)
	}

	// Гифка из поиска скачивается к нам и показывается видео.
	id, html := alice.sendOK("bob", map[string]string{"kind": "gif", "giphy": "abc"}, "", nil)
	if !strings.Contains(html, fmt.Sprintf(`<video src="/files/%d" autoplay loop muted`, id)) {
		t.Errorf("гифка из GIPHY: %s", html)
	}
	resp := bob.getFile(id)
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "video/mp4" {
		t.Errorf("файл гифки: статус %d, тип %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	// Ту же гифку второй раз не качаем — берём уже скачанный файл.
	bob.sendOK("alice", map[string]string{"kind": "gif", "giphy": "abc"}, "", nil)
	if n := downloads.Load(); n != 1 {
		t.Errorf("гифку скачали %d раз, ожидали 1", n)
	}

	// «Недавние»: гифку можно отправить ещё раз, но только из своего чата.
	p := alice.picker()
	if !p.Giphy || len(p.RecentGifs) != 1 || p.RecentGifs[0].Msg != id || !p.RecentGifs[0].Video {
		t.Fatalf("недавние GIF Алисы: %+v", p.RecentGifs)
	}
	alice.sendOK("bob", map[string]string{"kind": "gif", "gif_from": fmt.Sprint(id)}, "", nil)
	if st, _ := carol.send("alice", map[string]string{"kind": "gif", "gif_from": fmt.Sprint(id)}, "", nil); st != http.StatusUnprocessableEntity {
		t.Errorf("Кэрол пересылает гифку из чужого чата: статус %d", st)
	}
	if st, _ := alice.send("bob", map[string]string{"kind": "gif", "giphy": "../evil"}, "", nil); st != http.StatusUnprocessableEntity {
		t.Errorf("подозрительный id гифки: статус %d", st)
	}

	// Обычный файл .gif тоже становится гифкой — картинкой, а не видео.
	_, html = alice.sendOK("bob", nil, "anim.gif", gifPixel)
	if !strings.Contains(html, `class="msg-gif"`) || !strings.Contains(html, `alt="GIF"`) {
		t.Errorf("файл .gif: %s", html)
	}
}

func TestGifsWithoutKey(t *testing.T) {
	ts := newTestServer(t)
	alice := register(t, ts, "alice", "alice")
	register(t, ts, "bob", "bob")

	_, _, body := alice.get("/api/gifs?q=cat")
	if !strings.Contains(body, `"enabled":false`) {
		t.Errorf("без ключа поиск должен быть выключен: %s", body)
	}
	st, resp := alice.send("bob", map[string]string{"kind": "gif", "giphy": "abc"}, "", nil)
	if st != http.StatusUnprocessableEntity || !strings.Contains(resp.Error, "не настроен") {
		t.Errorf("гифка без ключа: статус %d, %q", st, resp.Error)
	}
}
