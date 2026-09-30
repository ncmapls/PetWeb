package storage

import (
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

// newUser создаёт пользователя с заполненным никнеймом.
func newUser(t *testing.T, s *Store, login, nickname string) *model.User {
	t.Helper()
	id, err := s.CreateUser(login, "hash")
	if err != nil {
		t.Fatal(err)
	}
	u := &model.User{ID: id, Login: login, Nickname: nickname}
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

	got, err := s.UserByNickname("alice_w")
	if err != nil || got.ID != alice.ID {
		t.Fatalf("поиск по нику без учёта регистра: %+v, %v", got, err)
	}

	id, hash, err := s.CredentialsByLogin("Alice")
	if err != nil || id != alice.ID || hash != "hash" {
		t.Errorf("CredentialsByLogin: id=%d hash=%q err=%v", id, hash, err)
	}
	if _, _, err := s.CredentialsByLogin("nobody"); !errors.Is(err, ErrNotFound) {
		t.Errorf("несуществующий логин: ожидали ErrNotFound, получили %v", err)
	}
	if _, err := s.UserByNickname("nobody"); !errors.Is(err, ErrNotFound) {
		t.Errorf("несуществующий ник: ожидали ErrNotFound, получили %v", err)
	}

	bob := newUser(t, s, "bob", "bob")
	bob.Nickname = "ALICE_W"
	if err := s.UpdateProfile(bob); !errors.Is(err, ErrDuplicate) {
		t.Errorf("занятый ник: ожидали ErrDuplicate, получили %v", err)
	}
}

func TestSearchUsers(t *testing.T) {
	s := newTestStore(t)
	me := newUser(t, s, "me", "me_alice")
	newUser(t, s, "u1", "alice_w")
	newUser(t, s, "u2", "malice")
	newUser(t, s, "u3", "bob")

	tests := []struct {
		query string
		want  []string
	}{
		{"ali", []string{"alice_w", "malice"}}, // начинающиеся с запроса — первыми
		{"ALI", []string{"alice_w", "malice"}}, // без учёта регистра
		{"_", []string{"alice_w"}},             // "_" ищется буквально, а не как «любой символ»
		{"%", nil},                             // "%" тоже
		{"zzz", nil},
	}
	for _, tt := range tests {
		users, err := s.SearchUsers(tt.query, me.ID, 20)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, u := range users {
			got = append(got, u.Nickname)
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
