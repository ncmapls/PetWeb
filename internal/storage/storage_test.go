package storage

import (
	"bytes"
	"errors"
	"path/filepath"
	"testing"

	"github.com/ncmapls/PetWeb/internal/model"
)

// newTestStore открывает чистую базу во временной папке теста.
// Папка и база удаляются автоматически после теста.
func newTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// newUser создаёт пользователя с заполненным профилем: тегом и никнеймом
// «Пользователь <логин>» (он нарочно не похож на тег).
func newUser(t *testing.T, s *Store, login, tag string) *model.User {
	t.Helper()
	id, err := s.CreateUser(login, "hash")
	if err != nil {
		t.Fatal(err)
	}
	u := &model.User{ID: id, Login: login, Tag: tag, Nickname: "Пользователь " + login}
	if err := s.UpdateProfile(u); err != nil {
		t.Fatal(err)
	}
	return u
}

func TestUsers(t *testing.T) {
	s := newTestStore(t)
	alice := newUser(t, s, "alice", "Alice_W")

	if _, err := s.CreateUser("ALICE", "hash"); !errors.Is(err, ErrDuplicate) {
		t.Errorf("логин без учёта регистра должен быть занят, получили %v", err)
	}

	got, err := s.UserByTag("alice_w")
	if err != nil || got.ID != alice.ID || got.Nickname != "Пользователь alice" {
		t.Fatalf("поиск по тегу без учёта регистра: %+v, %v", got, err)
	}

	id, hash, err := s.CredentialsByLogin("Alice")
	if err != nil || id != alice.ID || hash != "hash" {
		t.Errorf("CredentialsByLogin: id=%d hash=%q err=%v", id, hash, err)
	}
	if _, _, err := s.CredentialsByLogin("nobody"); !errors.Is(err, ErrNotFound) {
		t.Errorf("несуществующий логин: ожидали ErrNotFound, получили %v", err)
	}
	if _, err := s.UserByTag("nobody"); !errors.Is(err, ErrNotFound) {
		t.Errorf("несуществующий тег: ожидали ErrNotFound, получили %v", err)
	}

	bob := newUser(t, s, "bob", "bob")
	bob.Tag = "ALICE_W"
	if err := s.UpdateProfile(bob); !errors.Is(err, ErrDuplicate) {
		t.Errorf("занятый тег: ожидали ErrDuplicate, получили %v", err)
	}
	// А одинаковые никнеймы — можно: это просто имя для показа.
	bob.Tag, bob.Nickname = "bob", alice.Nickname
	if err := s.UpdateProfile(bob); err != nil {
		t.Errorf("одинаковый никнейм должен сохраняться: %v", err)
	}
}

func TestSearchUsers(t *testing.T) {
	s := newTestStore(t)
	me := newUser(t, s, "me", "me_alice")
	newUser(t, s, "u1", "alice_w")
	newUser(t, s, "u2", "malice")
	newUser(t, s, "u3", "bob")
	// Никнейм похож на запрос, но ищем только по тегу — zed не найдётся.
	zed := newUser(t, s, "u4", "zed")
	zed.Nickname = "alice из Зазеркалья"
	if err := s.UpdateProfile(zed); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		query string
		want  []string
	}{
		{"ali", []string{"alice_w", "malice"}}, // начинающиеся с запроса — первыми
		{"ALI", []string{"alice_w", "malice"}}, // без учёта регистра
		{"_", []string{"alice_w"}},             // "_" ищется буквально, а не как «любой символ»
		{"%", nil},                             // "%" тоже
		{"Зазеркалья", nil},                    // по никнейму не ищем
		{"zzz", nil},
	}
	for _, tt := range tests {
		users, err := s.SearchUsers(tt.query, me.ID, 20)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, u := range users {
			got = append(got, u.Tag)
		}
		if len(got) != len(tt.want) {
			t.Errorf("запрос %q: получили %v, ожидали %v", tt.query, got, tt.want)
			continue
		}
		for i := range got {
			if got[i] != tt.want[i] {
				t.Errorf("запрос %q: получили %v, ожидали %v", tt.query, got, tt.want)
				break
			}
		}
	}
}

func TestSessions(t *testing.T) {
	s := newTestStore(t)
	alice := newUser(t, s, "alice", "alice")

	token, err := s.CreateSession(alice.ID)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.UserBySession(token)
	if err != nil || got.ID != alice.ID {
		t.Fatalf("UserBySession: %+v, %v", got, err)
	}
	if _, err := s.UserBySession("чужой-токен"); !errors.Is(err, ErrNotFound) {
		t.Errorf("неизвестный токен: ожидали ErrNotFound, получили %v", err)
	}
	if err := s.DeleteSession(token); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UserBySession(token); !errors.Is(err, ErrNotFound) {
		t.Errorf("после выхода: ожидали ErrNotFound, получили %v", err)
	}
}

func TestPhotos(t *testing.T) {
	s := newTestStore(t)
	alice := newUser(t, s, "alice", "alice")

	for _, name := range []string{"first.png", "second.png"} {
		if err := s.AddPhoto(alice.ID, name); err != nil {
			t.Fatal(err)
		}
	}
	photos, err := s.PhotosByUser(alice.ID)
	if err != nil || len(photos) != 2 || photos[0].Filename != "second.png" {
		t.Fatalf("ожидали 2 фото, новое первым: %+v, %v", photos, err)
	}

	if err := s.DeletePhoto(photos[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PhotoByID(photos[0].ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("удалённое фото: ожидали ErrNotFound, получили %v", err)
	}
}

func TestSecret(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.Secret("device")
	if err != nil || len(first) != 32 {
		t.Fatalf("ключ: %x, %v", first, err)
	}
	other, _ := s.Secret("other")
	if bytes.Equal(first, other) {
		t.Error("у разных ключей должны быть разные значения")
	}
	s.Close()

	// После перезапуска (повторного открытия базы) ключ тот же.
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	again, err := s.Secret("device")
	if err != nil || !bytes.Equal(first, again) {
		t.Errorf("ключ изменился после перезапуска: %x → %x (%v)", first, again, err)
	}
}
