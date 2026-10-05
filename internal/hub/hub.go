// Package hub рассылает события («новое сообщение», «прочитано»)
// открытым вкладкам браузера.
//
// Каждая открытая вкладка держит с сервером долгое соединение /events
// (Server-Sent Events, см. server/events.go) и подписывается здесь на
// события своего пользователя. Когда что-то происходит, сервер вызывает
// Publish, и событие приходит во все вкладки этого пользователя сразу.
//
// Пакет ничего не знает про HTTP — это просто рассылка через каналы Go,
// поэтому его легко проверить тестами.
package hub

import "sync"

// bufferSize — сколько событий может ждать в очереди одной вкладки.
const bufferSize = 32

// Event — одно событие для браузера.
type Event struct {
	Name string // тип события: "message", "read"
	Data []byte // подробности в JSON
}

// Hub — подписки всех открытых вкладок.
type Hub struct {
	mu   sync.Mutex                        // защищает subs: к ней обращаются из разных горутин
	subs map[int64]map[chan Event]struct{} // id пользователя → каналы его вкладок

	done chan struct{} // закрывается при остановке сервера
	once sync.Once     // чтобы done закрылся ровно один раз
}

// New создаёт пустой Hub.
func New() *Hub {
	return &Hub{
		subs: make(map[int64]map[chan Event]struct{}),
		done: make(chan struct{}),
	}
}

// Subscribe подписывает одну вкладку пользователя userID.
// Возвращает канал, из которого читать события, и функцию отписки
// (её нужно вызвать, когда вкладка закрылась). Если канал закрылся сам,
// значит вкладка не успевала забирать события и была отключена (см. Publish).
func (h *Hub) Subscribe(userID int64) (<-chan Event, func()) {
	ch := make(chan Event, bufferSize)

	h.mu.Lock()
	if h.subs[userID] == nil {
		h.subs[userID] = make(map[chan Event]struct{})
	}
	h.subs[userID][ch] = struct{}{}
	h.mu.Unlock()

	unsubscribe := func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.remove(userID, ch)
	}
	return ch, unsubscribe
}

// Count — сколько вкладок пользователя userID подключено сейчас.
// По нему сервер не даёт одному человеку (или боту) открыть тысячи
// соединений /events.
func (h *Hub) Count(userID int64) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs[userID])
}

// Publish отправляет событие всем вкладкам пользователя userID.
//
// Publish никогда не ждёт: если очередь вкладки переполнена (например,
// у человека пропал интернет), вкладка отключается — её канал
// закрывается. Браузер сам переподключится и догрузит пропущенное,
// а зависшая вкладка не тормозит рассылку остальным.
func (h *Hub) Publish(userID int64, e Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs[userID] {
		select {
		case ch <- e:
		default:
			h.remove(userID, ch)
		}
	}
}

// remove отписывает канал и закрывает его. Повторный вызов для того же
// канала ничего не делает. Вызывать только под h.mu.
func (h *Hub) remove(userID int64, ch chan Event) {
	if _, ok := h.subs[userID][ch]; !ok {
		return
	}
	delete(h.subs[userID], ch)
	if len(h.subs[userID]) == 0 {
		delete(h.subs, userID)
	}
	close(ch)
}

// Done возвращает канал, который закрывается при остановке сервера:
// по этому сигналу долгие соединения /events завершаются.
func (h *Hub) Done() <-chan struct{} { return h.done }

// Close сообщает всем подписчикам, что сервер останавливается.
func (h *Hub) Close() { h.once.Do(func() { close(h.done) }) }
