package server

// chats.go — страница чата, догрузка истории, отметка «прочитано»
// и список чатов для левой панели.

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/ncmapls/PetWeb/internal/model"
	"github.com/ncmapls/PetWeb/internal/storage"
	"github.com/ncmapls/PetWeb/internal/view"
)

const (
	// historyPage — сколько сообщений показывать сразу и догружать
	// за раз при прокрутке вверх.
	historyPage = 50
	// catchUpLimit — сколько пропущенных сообщений отдавать вкладке,
	// которая потеряла связь. Если пропущено больше, она просто
	// перезагрузит страницу.
	catchUpLimit = 200
)

// chatPeer находит собеседника по {nickname} из адреса.
// Если его нет, сам отвечает 404 и возвращает nil. Писать самому себе
// нельзя — такой запрос отправляем на главную.
func (s *Server) chatPeer(w http.ResponseWriter, r *http.Request, me *model.User) *model.User {
	peer, err := s.store.UserByNickname(r.PathValue("nickname"))
	switch {
	case errors.Is(err, storage.ErrNotFound):
		if wantsJSON(r) {
			writeJSON(w, http.StatusNotFound, errorJSON{"Такого пользователя нет"})
		} else {
			s.render(w, r, http.StatusNotFound, view.PageNotFound, &view.Page{Me: me})
		}
		return nil
	case err != nil:
		s.serverError(w, err)
		return nil
	case peer.ID == me.ID:
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return nil
	}
	return peer
}

// chatPage показывает чат с человеком: последние сообщения и поле ввода.
// Если переписки ещё нет, страница просто пустая — сам чат появится
// в базе с первым сообщением (см. sendMessage).
// Открыть чат — значит прочитать его, поэтому здесь же ставится
// отметка «прочитано».
func (s *Server) chatPage(w http.ResponseWriter, r *http.Request, me *model.User) {
	peer := s.chatPeer(w, r, me)
	if peer == nil {
		return
	}
	data := &view.Page{Me: me, Peer: peer}

	chatID, err := s.store.FindChat(me.ID, peer.ID)
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		s.serverError(w, err)
		return
	}
	if err == nil {
		msgs, more, err := s.store.Messages(chatID, 0, historyPage)
		if err != nil {
			s.serverError(w, err)
			return
		}
		if len(msgs) > 0 {
			s.markRead(chatID, me, peer, msgs[len(msgs)-1].ID)
		}
		peerRead, err := s.store.LastRead(chatID, peer.ID)
		if err != nil {
			s.serverError(w, err)
			return
		}
		data.Messages = view.NewMessages(msgs, me.ID, peerRead)
		data.HasMore = more
	}
	s.render(w, r, http.StatusOK, view.PageChat, data)
}

// messagesResponse — ответ chatMessages.
type messagesResponse struct {
	HTML     string `json:"html"`     // сообщения, уже свёрстанные шаблоном "messages"
	More     bool   `json:"more"`     // есть ещё (старше — для ?before, новее — для ?after)
	PeerRead int64  `json:"peerRead"` // до какого сообщения дочитал собеседник
}

// chatMessages отдаёт кусок истории для JS (chat.js):
//   - ?before=ID — сообщения старше ID, когда человек листает вверх;
//   - ?after=ID  — сообщения новее ID, когда вкладка восстановила связь
//     и догружает всё, что пропустила.
func (s *Server) chatMessages(w http.ResponseWriter, r *http.Request, me *model.User) {
	peer := s.chatPeer(w, r, me)
	if peer == nil {
		return
	}
	var resp messagesResponse
	chatID, err := s.store.FindChat(me.ID, peer.ID)
	if errors.Is(err, storage.ErrNotFound) {
		writeJSON(w, http.StatusOK, resp) // переписки нет — и сообщений нет
		return
	}
	if err != nil {
		s.serverError(w, err)
		return
	}

	var msgs []*model.Message
	q := r.URL.Query()
	if after := q.Get("after"); after != "" {
		id, _ := strconv.ParseInt(after, 10, 64)
		msgs, resp.More, err = s.store.MessagesAfter(chatID, id, catchUpLimit)
	} else {
		id, _ := strconv.ParseInt(q.Get("before"), 10, 64)
		msgs, resp.More, err = s.store.Messages(chatID, id, historyPage)
	}
	if err != nil {
		s.serverError(w, err)
		return
	}
	if resp.PeerRead, err = s.store.LastRead(chatID, peer.ID); err != nil {
		s.serverError(w, err)
		return
	}
	if resp.HTML, err = s.views.Fragment("messages", view.NewMessages(msgs, me.ID, resp.PeerRead)); err != nil {
		s.serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// chatRead отмечает сообщения прочитанными до up_to включительно.
// JS вызывает его, когда в открытый чат приходит новое сообщение
// и вкладка видна на экране.
func (s *Server) chatRead(w http.ResponseWriter, r *http.Request, me *model.User) {
	peer := s.chatPeer(w, r, me)
	if peer == nil {
		return
	}
	upTo, err := strconv.ParseInt(r.FormValue("up_to"), 10, 64)
	if err != nil {
		http.Error(w, "up_to: нужен id сообщения", http.StatusBadRequest)
		return
	}
	chatID, err := s.store.FindChat(me.ID, peer.ID)
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		s.serverError(w, err)
		return
	}
	if err == nil {
		s.markRead(chatID, me, peer, upTo)
	}
	w.WriteHeader(http.StatusNoContent)
}

// dialogsAPI отдаёт свежий список чатов (HTML). live.js запрашивает его
// после переподключения, чтобы показать всё, что пришло без связи.
func (s *Server) dialogsAPI(w http.ResponseWriter, r *http.Request, me *model.User) {
	dialogs, err := s.store.Dialogs(me.ID)
	if err != nil {
		s.serverError(w, err)
		return
	}
	html, err := s.views.Fragment("dialogs", view.NewDialogs(dialogs, 0))
	if err != nil {
		s.serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		HTML string `json:"html"`
	}{html})
}
