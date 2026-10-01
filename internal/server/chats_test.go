package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/ncmapls/PetWeb/internal/attach"
)

// webmHead — начало WebM-файла: так начинаются записи голосовых
// и кружков из Chrome. Серверу для проверки формата хватает начала.
var webmHead = []byte("\x1a\x45\xdf\xa3\x9f\x42\x86\x81\x01\x42\xf7\x81\x01webm")

// sendResponse — ответ на отправку сообщения.
type sendResponse struct {
	Messages []sentMessage `json:"messages"`
	Error    string        `json:"error"`
}

// send отправляет сообщение так же, как chat.js: multipart-форма
// с заголовком Accept: application/json. filename == "" — без файла.
func (c *client) send(nickname string, fields map[string]string, filename string, content []byte) (int, sendResponse) {
	c.t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		mw.WriteField(k, v)
	}
	if filename != "" {
		fw, _ := mw.CreateFormFile("file", filename)
		fw.Write(content)
	}
	mw.Close()
	req, _ := http.NewRequest(http.MethodPost, c.base+"/chat/"+nickname+"/messages", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Accept", "application/json")
	status, _, respBody := c.do(req)
	var resp sendResponse
	if err := json.Unmarshal([]byte(respBody), &resp); err != nil {
		c.t.Fatalf("ответ не JSON (статус %d): %s", status, respBody)
	}
	return status, resp
}

// sendOK отправляет сообщение и проверяет, что оно ушло. Возвращает
// id и HTML первого сообщения из ответа.
func (c *client) sendOK(nickname string, fields map[string]string, filename string, content []byte) (int64, string) {
	c.t.Helper()
	status, resp := c.send(nickname, fields, filename, content)
	if status != http.StatusOK || len(resp.Messages) == 0 {
		c.t.Fatalf("отправка %v %q: статус %d, ошибка %q", fields, filename, status, resp.Error)
	}
	return resp.Messages[0].ID, resp.Messages[0].HTML
}

// getFile скачивает файл сообщения и возвращает ответ целиком.
func (c *client) getFile(id int64, header ...string) *http.Response {
	c.t.Helper()
	req, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("%s/files/%d", c.base, id), nil)
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	c.t.Cleanup(func() { resp.Body.Close() })
	return resp
}

// TestChatJourney проходит переписку от первого сообщения до скачивания файлов.
func TestChatJourney(t *testing.T) {
	ts := newTestServer(t)
	alice := register(t, ts, "alice", "alice")
	bob := register(t, ts, "bob", "bob")
	carol := register(t, ts, "carol", "carol")

	// Пустой чат открывается, а с собой и с несуществующим — нет.
	if st, _, body := bob.get("/chat/alice"); st != http.StatusOK || !strings.Contains(body, "Здесь пока пусто") {
		t.Fatalf("пустой чат: статус %d", st)
	}
	st, loc, _ := bob.get("/chat/bob")
	expectRedirect(t, "чат с самим собой", st, loc, "/")
	if st, _, _ := bob.get("/chat/nobody"); st != http.StatusNotFound {
		t.Errorf("чат с несуществующим: статус %d", st)
	}

	// Без JS: обычная форма и редирект обратно в чат.
	st, loc, _ = bob.postMultipart("/chat/alice/messages", map[string]string{"text": "Привет, Алиса!"}, nil)
	expectRedirect(t, "сообщение без JS", st, loc, "/chat/alice")
	st, loc, _ = bob.postMultipart("/chat/alice/messages", map[string]string{"text": "   "}, nil)
	expectRedirect(t, "пустое сообщение", st, loc, "/chat/alice")
	if _, _, body := bob.get("/chat/alice"); !strings.Contains(body, "Нельзя отправить пустое сообщение") || !strings.Contains(body, "Привет, Алиса!") {
		t.Fatal("в чате нет сообщения или ошибки о пустом сообщении")
	}

	// С JS: ответ — JSON с готовым HTML сообщения.
	_, html := alice.sendOK("bob", map[string]string{"text": "Привет, Боб! <b>жирный?</b>"}, "", nil)
	if !strings.Contains(html, `class="msg out"`) || !strings.Contains(html, "&lt;b&gt;") {
		t.Errorf("HTML своего сообщения: %s", html)
	}

	// Вложения: вид сообщения определяется по содержимому.
	photoID, html := alice.sendOK("bob", map[string]string{"text": "Моё фото"}, "photo.png", pngPixel)
	if !strings.Contains(html, "bubble--photo has-text") || !strings.Contains(html, "Моё фото") {
		t.Errorf("фото с подписью: %s", html)
	}
	fileID, html := alice.sendOK("bob", nil, "список дел.txt", []byte("купить молоко"))
	if !strings.Contains(html, "bubble--file") || !strings.Contains(html, "список дел.txt") {
		t.Errorf("файл: %s", html)
	}
	voiceID, html := bob.sendOK("alice", map[string]string{"kind": "voice", "duration": "5", "waveform": "0123456789"}, "voice.webm", webmHead)
	if !strings.Contains(html, "bubble--voice") || !strings.Contains(html, "0:05") {
		t.Errorf("голосовое: %s", html)
	}
	_, html = bob.sendOK("alice", map[string]string{"kind": "circle", "duration": "3"}, "circle.webm", webmHead)
	if !strings.Contains(html, `class="circle"`) || !strings.Contains(html, "0:03") {
		t.Errorf("кружок: %s", html)
	}

	// Ошибки: картинка вместо голосового, пустое сообщение, чужой ник.
	if st, resp := bob.send("alice", map[string]string{"kind": "voice"}, "voice.webm", pngPixel); st != http.StatusUnprocessableEntity || resp.Error == "" {
		t.Errorf("картинка вместо голосового: статус %d, %q", st, resp.Error)
	}
	if st, resp := bob.send("alice", map[string]string{"text": ""}, "", nil); st != http.StatusUnprocessableEntity || resp.Error == "" {
		t.Errorf("пустое сообщение: статус %d, %q", st, resp.Error)
	}
	if st, _ := bob.send("nobody", map[string]string{"text": "эй"}, "", nil); st != http.StatusNotFound {
		t.Errorf("сообщение несуществующему: статус %d", st)
	}

	// Файлы: участникам — можно, остальным — 404.
	resp := bob.getFile(photoID)
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "image/png" ||
		resp.Header.Get("X-Content-Type-Options") != "nosniff" || !strings.HasPrefix(resp.Header.Get("Content-Disposition"), "inline") {
		t.Errorf("фото: статус %d, заголовки %v", resp.StatusCode, resp.Header)
	}
	if resp := carol.getFile(photoID); resp.StatusCode != http.StatusNotFound {
		t.Errorf("фото из чужого чата: статус %d, ожидали 404", resp.StatusCode)
	}
	resp = bob.getFile(fileID)
	if resp.Header.Get("Content-Type") != "application/octet-stream" ||
		resp.Header.Get("Content-Disposition") != "attachment; filename*=utf-8''%D1%81%D0%BF%D0%B8%D1%81%D0%BE%D0%BA%20%D0%B4%D0%B5%D0%BB.txt" {
		t.Errorf("документ должен скачиваться под своим именем: %v", resp.Header)
	}
	resp = alice.getFile(voiceID, "Range", "bytes=0-3")
	if b, _ := io.ReadAll(resp.Body); resp.StatusCode != http.StatusPartialContent || !bytes.Equal(b, webmHead[:4]) ||
		resp.Header.Get("Content-Type") != "audio/webm" {
		t.Errorf("голосовое по частям (Range): статус %d, тип %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}

	// Список чатов: у Алисы — чат с Бобом и непрочитанные от него.
	var list struct{ HTML string }
	_, _, body := alice.get("/api/chats")
	json.Unmarshal([]byte(body), &list)
	if !strings.Contains(list.HTML, `href="/chat/bob"`) || !strings.Contains(list.HTML, "Видеосообщение") || !strings.Contains(list.HTML, `class="unread">3<`) {
		t.Errorf("список чатов Алисы: %s", list.HTML)
	}
	// Алиса открыла чат — всё прочитано, у Боба появились две галочки.
	alice.get("/chat/bob")
	_, _, body = alice.get("/api/chats")
	json.Unmarshal([]byte(body), &list)
	if strings.Contains(list.HTML, `class="unread"`) {
		t.Error("после открытия чата непрочитанных быть не должно")
	}
	if _, _, body = bob.get("/chat/alice"); !strings.Contains(body, "msg out is-read") {
		t.Error("у Боба его сообщения должны стать прочитанными")
	}

	// История по частям: ?before и ?after.
	var page messagesResponse
	_, _, body = alice.get(fmt.Sprintf("/chat/bob/messages?before=%d", photoID))
	json.Unmarshal([]byte(body), &page)
	if strings.Count(page.HTML, `class="msg `) != 2 || page.More { // «Привет, Алиса!» и «Привет, Боб!»
		t.Errorf("сообщения до фото: %d шт., more=%v", strings.Count(page.HTML, `class="msg `), page.More)
	}
	_, _, body = alice.get(fmt.Sprintf("/chat/bob/messages?after=%d", voiceID))
	json.Unmarshal([]byte(body), &page)
	if strings.Count(page.HTML, `class="msg `) != 1 || !strings.Contains(page.HTML, `class="circle"`) {
		t.Errorf("сообщения после голосового: %s", page.HTML)
	}

	// Отметка «прочитано» от JS.
	if st, _, _ := bob.postForm("/chat/alice/read", url.Values{"up_to": {fmt.Sprint(fileID)}}); st != http.StatusNoContent {
		t.Errorf("отметка о прочтении: статус %d", st)
	}
}

// TestSendTooLargeFile проверяет, что файл больше 100 МБ не сохраняется.
// Тело запроса генерируется на лету через io.Pipe, чтобы не держать
// 100 МБ в памяти.
func TestSendTooLargeFile(t *testing.T) {
	if testing.Short() {
		t.Skip("тяжёлый тест: передаёт 100 МБ")
	}
	ts := newTestServer(t)
	alice := register(t, ts, "alice", "alice")
	register(t, ts, "bob", "bob")

	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		fw, _ := mw.CreateFormFile("file", "big.bin")
		fw.Write(pngPixel)
		io.CopyN(fw, zeroReader{}, attach.MaxSize+1-int64(len(pngPixel)))
		mw.Close()
		pw.Close()
	}()
	req, _ := http.NewRequest(http.MethodPost, alice.base+"/chat/bob/messages", pr)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Accept", "application/json")
	if st, _, body := alice.do(req); st != http.StatusRequestEntityTooLarge {
		t.Fatalf("статус %d, ожидали 413: %s", st, body)
	}
	if _, _, body := alice.get("/chat/bob"); !strings.Contains(body, "Здесь пока пусто") {
		t.Error("слишком большой файл не должен попасть в чат")
	}
}

// zeroReader бесконечно отдаёт нулевые байты.
type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

// ---------- Поток событий ----------

// sseEvent — одно событие из потока /events.
type sseEvent struct{ name, data string }

// listen открывает поток событий /events от имени клиента и возвращает
// канал, в который приходят события. Поток закрывается в конце теста.
func (c *client) listen() <-chan sseEvent {
	c.t.Helper()
	resp, err := c.http.Get(c.base + "/events")
	if err != nil {
		c.t.Fatal(err)
	}
	c.t.Cleanup(func() { resp.Body.Close() })
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "text/event-stream" {
		c.t.Fatalf("/events: статус %d, тип %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}

	events := make(chan sseEvent, 16)
	go func() {
		defer close(events)
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		var e sseEvent
		for sc.Scan() {
			switch line := sc.Text(); {
			case line == "" && e.name != "": // пустая строка — конец события
				events <- e
				e = sseEvent{}
			case strings.HasPrefix(line, "event: "):
				e.name = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				e.data = strings.TrimPrefix(line, "data: ")
			}
		}
	}()
	return events
}

// waitEvent ждёт событие с именем name (не дольше 5 секунд).
func waitEvent(t *testing.T, events <-chan sseEvent, name string) liveEvent {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case e, ok := <-events:
			if !ok {
				t.Fatalf("поток закрылся, а события %q не было", name)
			}
			if e.name != name {
				continue
			}
			var le liveEvent
			if err := json.Unmarshal([]byte(e.data), &le); err != nil {
				t.Fatalf("событие %q: %v", name, err)
			}
			return le
		case <-timeout:
			t.Fatalf("не дождались события %q", name)
		}
	}
}

// TestLiveEvents проверяет, что сообщения и отметки о прочтении
// приходят в открытые вкладки сразу.
func TestLiveEvents(t *testing.T) {
	ts := newTestServer(t)
	alice := register(t, ts, "alice", "alice")
	bob := register(t, ts, "bob", "bob")
	aliceTab := alice.listen()
	bobTab := bob.listen()

	id, _ := alice.sendOK("bob", map[string]string{"text": "Ты тут?"}, "", nil)

	got := waitEvent(t, bobTab, "message")
	if got.ID != id || !strings.Contains(got.HTML, `class="msg in"`) || !strings.Contains(got.HTML, "Ты тут?") ||
		!strings.Contains(got.Dialog, `class="unread">1<`) {
		t.Errorf("у Боба: %+v", got)
	}
	// Своё сообщение тоже приходит — в другие вкладки отправителя.
	if got := waitEvent(t, aliceTab, "message"); got.ID != id || !strings.Contains(got.HTML, `class="msg out"`) {
		t.Errorf("у Алисы: %+v", got)
	}

	// Боб прочитал — Алисе приходят две галочки, Бобу — пустой счётчик.
	bob.postForm("/chat/alice/read", url.Values{"up_to": {fmt.Sprint(id)}})
	if got := waitEvent(t, aliceTab, "read"); got.ReadUpTo != id || !strings.Contains(got.Dialog, "is-read") {
		t.Errorf("отметка о прочтении у Алисы: %+v", got)
	}
	if got := waitEvent(t, bobTab, "read"); strings.Contains(got.Dialog, `class="unread"`) {
		t.Errorf("у Боба после прочтения остался счётчик: %+v", got)
	}
}

// TestShutdownEndsEventStreams проверяет, что открытые вкладки не мешают
// остановить сервер: main.go регистрирует app.Close через RegisterOnShutdown,
// и потоки /events завершаются сразу, а не держат Shutdown до таймаута.
func TestShutdownEndsEventStreams(t *testing.T) {
	app := newTestApp(t)
	ts := httptest.NewUnstartedServer(app.Handler())
	ts.Config.RegisterOnShutdown(app.Close) // так же, как в main.go
	ts.Start()
	t.Cleanup(ts.Close)

	alice := register(t, ts, "alice", "alice")
	alice.listen()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	start := time.Now()
	if err := ts.Config.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v — открытый поток /events не дал серверу остановиться", err)
	}
	if took := time.Since(start); took > time.Second {
		t.Errorf("остановка заняла %s", took)
	}
}
