package view

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ncmapls/PetWeb/internal/model"
	"github.com/ncmapls/PetWeb/web"
)

// testMessages — по сообщению каждого вида: alice (id 1) пишет bob (id 2).
func testMessages() []*model.Message {
	now := time.Now()
	return []*model.Message{
		{ID: 1, SenderID: 1, Kind: model.KindText, Text: "Привет! Смотри https://go.dev", CreatedAt: now},
		{ID: 2, SenderID: 2, Kind: model.KindPhoto, FileType: "image/png", CreatedAt: now},
		{ID: 3, SenderID: 2, Kind: model.KindVideo, FileType: "video/mp4", Text: "подпись", CreatedAt: now},
		{ID: 4, SenderID: 1, Kind: model.KindVoice, FileType: "audio/webm", Duration: 7, Waveform: "0123456789", CreatedAt: now},
		{ID: 5, SenderID: 2, Kind: model.KindCircle, FileType: "video/webm", Duration: 12, CreatedAt: now},
		{ID: 6, SenderID: 1, Kind: model.KindFile, FileName: "отчёт.pdf", FileSize: 123456, CreatedAt: now},
	}
}

// TestAllPagesRender отрисовывает каждую страницу с тестовыми данными.
// Ошибки в шаблонах (опечатка в имени поля, несуществующий блок)
// обнаруживаются только при отрисовке — этот тест ловит их заранее.
func TestAllPagesRender(t *testing.T) {
	r, err := New(web.Templates)
	if err != nil {
		t.Fatal(err)
	}
	me := &model.User{ID: 1, Login: "alice", Tag: "alice", Nickname: "Алиса", Avatar: "a.png", About: "Привет", BirthDate: "2000-03-12"}
	bob := &model.User{ID: 2, Login: "bob", Tag: "bob", Nickname: "Боб"}
	msgs := testMessages()
	data := &Page{
		Me:       me,
		Profile:  me,
		Photos:   []model.Photo{{ID: 1, UserID: 1, Filename: "p.png"}},
		IsOwn:    true,
		Error:    "Тестовая ошибка",
		Peer:     bob,
		Messages: NewMessages(msgs, me.ID, 4),
		HasMore:  true,
		Dialogs:  NewDialogs([]*model.Dialog{{ChatID: 1, Peer: bob, Last: msgs[5], Unread: 2, PeerRead: 4}}, bob.ID),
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

// TestFragments проверяет кусочки, которые сервер рассылает во вкладки:
// у автора сообщение справа и с галочками, у получателя — слева.
func TestFragments(t *testing.T) {
	r, err := New(web.Templates)
	if err != nil {
		t.Fatal(err)
	}
	msgs := testMessages()

	mine, err := r.Fragment("message", NewMessage(msgs[0], 1, 1))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`class="msg out is-read"`, `data-id="1"`, `class="ticks"`, `<a href="https://go.dev"`} {
		if !strings.Contains(mine, want) {
			t.Errorf("своё сообщение: нет %q в\n%s", want, mine)
		}
	}
	theirs, _ := r.Fragment("message", NewMessage(msgs[0], 2, 0))
	if !strings.Contains(theirs, `class="msg in"`) || strings.Contains(theirs, "ticks") {
		t.Errorf("чужое сообщение должно быть слева и без галочек:\n%s", theirs)
	}

	voice, _ := r.Fragment("message", NewMessage(msgs[3], 1, 0))
	if !strings.Contains(voice, "0:07") || strings.Count(voice, "<span style=") != 10 {
		t.Errorf("голосовое: нет длительности или столбиков волны:\n%s", voice)
	}

	dialog, err := r.Fragment("dialog", Dialog{Dialog: &model.Dialog{ChatID: 7, Peer: &model.User{ID: 2, Tag: "bob", Nickname: "Боб Строитель"}, Last: msgs[5], Unread: 3}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`href="/chat/bob"`, "Боб Строитель", `data-chat="7"`, "отчёт.pdf", `class="unread">3<`} {
		if !strings.Contains(dialog, want) {
			t.Errorf("строка списка чатов: нет %q в\n%s", want, dialog)
		}
	}
}

func TestLinkify(t *testing.T) {
	cases := map[string]string{
		"без ссылок <b>":           "без ссылок &lt;b&gt;",
		"см. https://go.dev.":      `см. <a href="https://go.dev" target="_blank" rel="noopener noreferrer">https://go.dev</a>.`,
		"(https://go.dev)":         `(<a href="https://go.dev" target="_blank" rel="noopener noreferrer">https://go.dev</a>)`,
		`https://a.b/?x=1&y="><i>`: `<a href="https://a.b/?x=1&amp;y=" target="_blank" rel="noopener noreferrer">https://a.b/?x=1&amp;y=</a>&#34;&gt;&lt;i&gt;`,
		"javascript:alert(1)":      "javascript:alert(1)",
	}
	for in, want := range cases {
		if got := string(linkify(in)); got != want {
			t.Errorf("linkify(%q)\n получили %s\n ожидали  %s", in, got, want)
		}
	}
}

func TestChatFormatters(t *testing.T) {
	sizes := map[int64]string{0: "0 Б", 850: "850 Б", 1536: "1,5 КБ", 15 << 10: "15 КБ", 100 << 20: "100 МБ", 3 << 30: "3 ГБ"}
	for n, want := range sizes {
		if got := fileSize(n); got != want {
			t.Errorf("fileSize(%d) = %q, ожидали %q", n, got, want)
		}
	}
	durations := map[int]string{0: "0:00", 7: "0:07", 65: "1:05", 3723: "1:02:03"}
	for n, want := range durations {
		if got := duration(n); got != want {
			t.Errorf("duration(%d) = %q, ожидали %q", n, got, want)
		}
	}
	if got := waveform("09"); len(got) != 2 || got[0] != 15 || got[1] != 100 {
		t.Errorf("waveform(\"09\") = %v", got)
	}

	now := time.Date(2026, 9, 30, 12, 0, 0, 0, time.UTC) // среда
	times := map[time.Time]string{
		now.Add(-2 * time.Hour):                        "10:00",
		now.AddDate(0, 0, -1):                          "Вт",
		now.AddDate(0, 0, -6):                          "Чт",
		now.AddDate(0, 0, -7):                          "23.09.26",
		time.Date(2026, 9, 29, 23, 59, 0, 0, time.UTC): "Вт", // вчера, хоть и 12 часов назад
	}
	for tm, want := range times {
		if got := listTime(tm, now); got != want {
			t.Errorf("listTime(%s) = %q, ожидали %q", tm, got, want)
		}
	}
}

// TestBuiltinStickersExist проверяет, что у каждого стикера из каталога
// (model.BuiltinPacks) есть картинка: опечатка в имени сломала бы стикер.
func TestBuiltinStickersExist(t *testing.T) {
	for _, pack := range model.BuiltinPacks {
		for _, name := range pack.Stickers {
			path := "stickers/" + pack.ID + "/" + name + ".svg"
			if _, err := fs.Stat(web.Static, path); err != nil {
				t.Errorf("нет картинки стикера %s: %v", path, err)
			}
		}
	}
}

func TestStickerURL(t *testing.T) {
	cases := map[string]string{
		"cat/hello": "/static/stickers/cat/hello.svg",
		"u/abc.png": "/uploads/abc.png",
		"cat/nope":  "",
		"../../x":   "",
	}
	for ref, want := range cases {
		if got := StickerURL(ref); got != want {
			t.Errorf("StickerURL(%q) = %q, ожидали %q", ref, got, want)
		}
	}
}

func TestEmojiCount(t *testing.T) {
	cases := map[string]int{
		"😀":        1,
		"😀😂":       2,
		"😀 😂 🎉":    3,
		"😀😀😀😀":     0, // больше трёх — обычным текстом
		"❤️":       1, // сердце + «показать цветным»
		"👍🏽":       1, // жест + оттенок кожи
		"👨‍👩‍👧":    1, // семья: три эмодзи, склеенные ZWJ
		"🇷🇺🇺🇸":     2, // два флага
		"Привет 😀": 0,
		"→":        0, // текстовая стрелка — не эмодзи
		"":         0,
		"123":      0,
	}
	for text, want := range cases {
		if got := emojiCount(text); got != want {
			t.Errorf("emojiCount(%q) = %d, ожидали %d", text, got, want)
		}
	}
}

// TestStickerAndGifFragments проверяет разметку стикеров, GIF и крупных эмодзи.
func TestStickerAndGifFragments(t *testing.T) {
	r, err := New(web.Templates)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	cases := []struct {
		msg        *model.Message
		want, deny []string
	}{
		{&model.Message{ID: 1, SenderID: 2, Kind: model.KindSticker, Sticker: "cat/love", CreatedAt: now},
			[]string{`class="sticker"`, `src="/static/stickers/cat/love.svg"`}, []string{"data-sticker", "bubble"}},
		{&model.Message{ID: 2, SenderID: 2, Kind: model.KindSticker, Sticker: "u/abc.png", CreatedAt: now},
			[]string{`data-sticker="u/abc.png"`, `src="/uploads/abc.png"`}, nil},
		{&model.Message{ID: 3, SenderID: 2, Kind: model.KindGIF, FileType: "video/mp4", CreatedAt: now},
			[]string{`class="msg-gif"`, `<video src="/files/3" autoplay loop muted playsinline>`, "gif-badge"}, []string{"<img"}},
		{&model.Message{ID: 4, SenderID: 2, Kind: model.KindGIF, FileType: "image/gif", CreatedAt: now},
			[]string{`<img src="/files/4" alt="GIF"`}, []string{"<video"}},
		{&model.Message{ID: 5, SenderID: 2, Kind: model.KindText, Text: "😀🎉", CreatedAt: now},
			[]string{`class="big-emoji big-emoji--2"`}, []string{"bubble"}},
	}
	for _, tt := range cases {
		html, err := r.Fragment("message", NewMessage(tt.msg, 1, 0))
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range tt.want {
			if !strings.Contains(html, s) {
				t.Errorf("сообщение %d: нет %q в\n%s", tt.msg.ID, s, html)
			}
		}
		for _, s := range tt.deny {
			if strings.Contains(html, s) {
				t.Errorf("сообщение %d: лишнее %q в\n%s", tt.msg.ID, s, html)
			}
		}
	}
}
