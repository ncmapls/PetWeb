package server

// events.go — «живые» обновления: новые сообщения и отметки о прочтении
// приходят в открытые вкладки сразу, без перезагрузки страницы.
//
// Как это устроено. Каждая вкладка открывает GET /events и не закрывает
// его: это Server-Sent Events (SSE) — обычный HTTP-ответ, который сервер
// пишет по кусочку, когда что-то происходит. Формат простой:
//
//	event: message
//	data: {"chat":1,"html":"..."}
//	(пустая строка — конец события)
//
// В браузере его читает встроенный EventSource (static/js/live.js):
// он сам переподключается при обрыве. Почему не WebSocket: нам нужно
// только «сервер → браузер», а сообщения браузер и так отправляет
// обычными POST-запросами. SSE — это просто HTTP, для него не нужны
// ни сторонние библиотеки, ни особый протокол.

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/ncmapls/PetWeb/internal/hub"
	"github.com/ncmapls/PetWeb/internal/model"
	"github.com/ncmapls/PetWeb/internal/view"
)

// pingInterval — как часто слать пустой комментарий, если событий нет.
// Без него долго молчащее соединение могут закрыть прокси или сам браузер.
const pingInterval = 25 * time.Second

// events — поток событий для одной вкладки (GET /events).
//
// Обработчик подписывается на события пользователя в hub и в цикле
// ждёт одно из четырёх: вкладку закрыли, сервер останавливается,
// пришло событие, пора отправить ping. После каждой записи вызывается
// Flush — иначе Go копил бы ответ в буфере, и браузер ничего бы не увидел.
func (s *Server) events(w http.ResponseWriter, r *http.Request, me *model.User) {
	events, unsubscribe := s.hub.Subscribe(me.ID)
	defer unsubscribe()
	// Каждая вкладка держит соединение и немного памяти сервера, поэтому
	// у одного человека их не больше maxTabs: иначе бот открыл бы тысячи.
	// Считаем уже после подписки — так одновременные запросы не проскочат
	// лимит вместе.
	if s.hub.Count(me.ID) > maxTabs {
		http.Error(w, fmt.Sprintf("Открыто больше %d вкладок PetWeb — закройте лишние", maxTabs), http.StatusTooManyRequests)
		return
	}

	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")

	// retry — через сколько миллисекунд браузеру переподключаться после обрыва.
	fmt.Fprint(w, "retry: 3000\n\n")
	if rc.Flush() != nil {
		return
	}

	ping := time.NewTicker(pingInterval)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done(): // вкладку закрыли или ушли на другую страницу
			return
		case <-s.hub.Done(): // сервер останавливается
			return
		case e, ok := <-events:
			if !ok { // вкладка не успевала за событиями и была отключена (см. hub.Publish)
				return
			}
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e.Name, e.Data)
		case <-ping.C:
			fmt.Fprint(w, ": ping\n\n") // строка с двоеточием — комментарий, браузер его пропустит
		}
		if rc.Flush() != nil { // соединение оборвалось
			return
		}
	}
}

// liveEvent — данные события для браузера. Пустые поля в JSON не попадают.
type liveEvent struct {
	Chat     int64  `json:"chat"`
	Peer     int64  `json:"peer"`               // собеседник с точки зрения получателя
	ID       int64  `json:"id,omitempty"`       // id нового сообщения
	HTML     string `json:"html,omitempty"`     // новое сообщение, уже свёрстанное
	ReadUpTo int64  `json:"readUpTo,omitempty"` // собеседник прочитал ваши сообщения до этого id
	Dialog   string `json:"dialog,omitempty"`   // обновлённая строка в списке чатов
}

// publishMessage рассылает новое сообщение открытым вкладкам обоих
// собеседников. Каждому — своим HTML: у отправителя сообщение справа
// и с галочкой, у получателя — слева. Вместе с сообщением уходит
// обновлённая строка списка чатов (новый текст, время, счётчик).
// Возвращает HTML сообщения глазами отправителя — его получит JS,
// который отправлял сообщение.
func (s *Server) publishMessage(chatID int64, m *model.Message, sender, recipient *model.User) string {
	// Сообщение только что отправлено — прочитать его ещё не успели (peerRead = 0).
	senderHTML := s.fragment("message", view.NewMessage(m, sender.ID, 0))
	recipientHTML := s.fragment("message", view.NewMessage(m, recipient.ID, 0))
	s.publish(sender.ID, "message", liveEvent{Chat: chatID, Peer: recipient.ID, ID: m.ID, HTML: senderHTML})
	s.publish(recipient.ID, "message", liveEvent{Chat: chatID, Peer: sender.ID, ID: m.ID, HTML: recipientHTML})
	return senderHTML
}

// markRead ставит отметку «reader прочитал чат до upTo» и, если она
// сдвинулась, сообщает об этом: собеседнику — чтобы у его сообщений
// появились две галочки, а другим вкладкам читателя — чтобы в списке
// чатов пропал счётчик непрочитанных.
func (s *Server) markRead(chatID int64, reader, peer *model.User, upTo int64) {
	changed, err := s.store.MarkRead(chatID, reader.ID, upTo)
	if err != nil {
		log.Printf("отметка о прочтении: %v", err)
		return
	}
	if !changed {
		return
	}
	s.publish(reader.ID, "read", liveEvent{Chat: chatID, Peer: peer.ID})
	s.publish(peer.ID, "read", liveEvent{Chat: chatID, Peer: reader.ID, ReadUpTo: upTo})
}

// publish дополняет событие строкой списка чатов (глазами получателя)
// и отправляет его во все вкладки пользователя userID.
func (s *Server) publish(userID int64, name string, e liveEvent) {
	if d, err := s.store.Dialog(e.Chat, userID); err == nil {
		e.Dialog = s.fragment("dialog", view.Dialog{Dialog: d})
	} else {
		log.Printf("строка списка чатов: %v", err)
	}
	data, err := json.Marshal(e)
	if err != nil {
		log.Printf("событие %s: %v", name, err)
		return
	}
	s.hub.Publish(userID, hub.Event{Name: name, Data: data})
}

// fragment рисует кусочек шаблона. При ошибке пишет её в лог и
// возвращает "": событие всё равно уйдёт, а вкладка догрузит
// недостающее при следующем обновлении.
func (s *Server) fragment(name string, data any) string {
	html, err := s.views.Fragment(name, data)
	if err != nil {
		log.Printf("шаблон %s: %v", name, err)
	}
	return html
}
