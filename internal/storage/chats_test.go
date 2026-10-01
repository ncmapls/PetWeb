package storage

import (
	"errors"
	"testing"

	"github.com/ncmapls/PetWeb/internal/model"
)

// send сохраняет текстовое сообщение и возвращает его.
func send(t *testing.T, s *Store, chatID, senderID int64, text string) *model.Message {
	t.Helper()
	m := &model.Message{ChatID: chatID, SenderID: senderID, Kind: model.KindText, Text: text}
	if err := s.AddMessage(m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestEnsureChat(t *testing.T) {
	s := newTestStore(t)
	alice := newUser(t, s, "alice", "alice")
	bob := newUser(t, s, "bob", "bob")

	if _, err := s.FindChat(alice.ID, bob.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("до первого сообщения чата быть не должно: %v", err)
	}
	id1, err := s.EnsureChat(alice.ID, bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	id2, err := s.EnsureChat(bob.ID, alice.ID) // с другой стороны — тот же чат
	if err != nil || id2 != id1 {
		t.Fatalf("второй вызов вернул чат %d (%v), ожидали %d", id2, err, id1)
	}
	if found, err := s.FindChat(bob.ID, alice.ID); err != nil || found != id1 {
		t.Fatalf("FindChat: %d, %v", found, err)
	}

	carol := newUser(t, s, "carol", "carol")
	for _, tt := range []struct {
		user *model.User
		want bool
	}{{alice, true}, {bob, true}, {carol, false}} {
		if ok, err := s.IsMember(id1, tt.user.ID); err != nil || ok != tt.want {
			t.Errorf("IsMember(%s) = %v, %v", tt.user.Nickname, ok, err)
		}
	}
}

func TestMessagesHistory(t *testing.T) {
	s := newTestStore(t)
	alice := newUser(t, s, "alice", "alice")
	bob := newUser(t, s, "bob", "bob")
	chat, _ := s.EnsureChat(alice.ID, bob.ID)

	var sent []*model.Message
	for _, text := range []string{"1", "2", "3", "4", "5"} {
		sent = append(sent, send(t, s, chat, alice.ID, text))
	}

	// Последние две — от старых к новым, и есть ещё.
	page, more, err := s.Messages(chat, 0, 2)
	if err != nil || !more || len(page) != 2 || page[0].Text != "4" || page[1].Text != "5" {
		t.Fatalf("первая страница: %v, more=%v, err=%v", texts(page), more, err)
	}
	// Следующая страница — старше первого показанного.
	page, more, _ = s.Messages(chat, page[0].ID, 2)
	if more != true || texts(page) != "2,3" {
		t.Fatalf("вторая страница: %v, more=%v", texts(page), more)
	}
	page, more, _ = s.Messages(chat, page[0].ID, 2)
	if more || texts(page) != "1" {
		t.Fatalf("последняя страница: %v, more=%v", texts(page), more)
	}

	after, more, _ := s.MessagesAfter(chat, sent[2].ID, 10)
	if more || texts(after) != "4,5" {
		t.Errorf("MessagesAfter: %v, more=%v", texts(after), more)
	}

	got, err := s.MessageByID(sent[0].ID)
	if err != nil || got.Text != "1" || got.CreatedAt.IsZero() || !got.CreatedAt.Equal(sent[0].CreatedAt) {
		t.Errorf("MessageByID: %+v, %v", got, err)
	}
	if _, err := s.MessageByID(999); !errors.Is(err, ErrNotFound) {
		t.Errorf("несуществующее сообщение: ожидали ErrNotFound, получили %v", err)
	}
}

func TestDialogsAndReadMarks(t *testing.T) {
	s := newTestStore(t)
	alice := newUser(t, s, "alice", "alice")
	bob := newUser(t, s, "bob", "bob")
	carol := newUser(t, s, "carol", "carol")

	withBob, _ := s.EnsureChat(alice.ID, bob.ID)
	withCarol, _ := s.EnsureChat(alice.ID, carol.ID)
	send(t, s, withBob, bob.ID, "привет")
	last := send(t, s, withBob, bob.ID, "как дела?")
	send(t, s, withCarol, alice.ID, "привет, Кэрол")

	// Сверху — чат с самым свежим сообщением.
	dialogs, err := s.Dialogs(alice.ID)
	if err != nil || len(dialogs) != 2 {
		t.Fatalf("Dialogs: %d чатов, %v", len(dialogs), err)
	}
	if dialogs[0].Peer.Nickname != "carol" || dialogs[1].Peer.Nickname != "bob" {
		t.Errorf("порядок чатов: %s, %s", dialogs[0].Peer.Nickname, dialogs[1].Peer.Nickname)
	}
	if d := dialogs[1]; d.Unread != 2 || d.Last.Text != "как дела?" || d.LastOut() {
		t.Errorf("чат с Бобом: непрочитанных %d, последнее %q, LastOut=%v", d.Unread, d.Last.Text, d.LastOut())
	}
	if d := dialogs[0]; d.Unread != 0 || !d.LastOut() || d.LastRead() {
		t.Errorf("чат с Кэрол: непрочитанных %d, LastOut=%v, LastRead=%v", d.Unread, d.LastOut(), d.LastRead())
	}

	// Прочитать «наперёд» нельзя, а обычная отметка сдвигается один раз.
	if changed, err := s.MarkRead(withBob, alice.ID, last.ID+100); err != nil || changed {
		t.Errorf("отметка дальше последнего сообщения: changed=%v, %v", changed, err)
	}
	if changed, err := s.MarkRead(withBob, alice.ID, last.ID); err != nil || !changed {
		t.Errorf("первая отметка: changed=%v, %v", changed, err)
	}
	if changed, _ := s.MarkRead(withBob, alice.ID, last.ID); changed {
		t.Error("повторная отметка ничего не должна менять")
	}

	d, err := s.Dialog(withBob, alice.ID)
	if err != nil || d.Unread != 0 {
		t.Errorf("после прочтения: непрочитанных %d, %v", d.Unread, err)
	}
	// У Боба его последнее сообщение теперь «прочитано» (две галочки).
	d, _ = s.Dialog(withBob, bob.ID)
	if !d.LastOut() || !d.LastRead() {
		t.Errorf("у Боба: LastOut=%v, LastRead=%v", d.LastOut(), d.LastRead())
	}
	if read, _ := s.LastRead(withBob, alice.ID); read != last.ID {
		t.Errorf("LastRead = %d, ожидали %d", read, last.ID)
	}
	// Чужой чат в выборку не попадает.
	if _, err := s.Dialog(withBob, carol.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("чужой чат: ожидали ErrNotFound, получили %v", err)
	}
}

// texts склеивает тексты сообщений через запятую — для коротких проверок.
func texts(msgs []*model.Message) string {
	out := ""
	for i, m := range msgs {
		if i > 0 {
			out += ","
		}
		out += m.Text
	}
	return out
}
