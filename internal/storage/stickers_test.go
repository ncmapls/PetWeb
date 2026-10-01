package storage

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/ncmapls/PetWeb/internal/model"
)

func TestStickers(t *testing.T) {
	s := newTestStore(t)
	alice := newUser(t, s, "alice", "alice")
	bob := newUser(t, s, "bob", "bob")

	first, err := s.AddSticker(alice.ID, "a.png")
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.AddSticker(alice.ID, "a.png") // повторно — тот же стикер
	if err != nil || again.ID != first.ID {
		t.Fatalf("повторное добавление: %+v, %v", again, err)
	}
	s.AddSticker(alice.ID, "b.png")

	list, err := s.Stickers(alice.ID)
	if err != nil || len(list) != 2 || list[0].File != "b.png" {
		t.Fatalf("набор Алисы (новые первыми): %+v, %v", list, err)
	}
	if has, _ := s.HasSticker(bob.ID, "a.png"); has {
		t.Error("у Боба этого стикера нет")
	}

	// Чужой стикер удалить нельзя, свой — можно.
	if deleted, _ := s.DeleteSticker(bob.ID, first.ID); deleted {
		t.Error("Боб удалил стикер Алисы")
	}
	if deleted, err := s.DeleteSticker(alice.ID, first.ID); err != nil || !deleted {
		t.Fatalf("удаление своего стикера: %v, %v", deleted, err)
	}
	if has, _ := s.HasSticker(alice.ID, "a.png"); has {
		t.Error("стикер остался в наборе после удаления")
	}

	// Картинку, которую отправляли стикером, можно сохранить к себе,
	// даже если её уже нет ни в чьём наборе.
	if ok, _ := s.IsStickerFile("a.png"); ok {
		t.Error("a.png больше не стикер: её нет в наборах и в сообщениях")
	}
	chat, _ := s.EnsureChat(alice.ID, bob.ID)
	s.AddMessage(&model.Message{ChatID: chat, SenderID: alice.ID, Kind: model.KindSticker, Sticker: "u/a.png"})
	if ok, err := s.IsStickerFile("a.png"); err != nil || !ok {
		t.Errorf("отправленный стикер должен находиться: %v, %v", ok, err)
	}
}

func TestRecentGifs(t *testing.T) {
	s := newTestStore(t)
	alice := newUser(t, s, "alice", "alice")
	bob := newUser(t, s, "bob", "bob")
	chat, _ := s.EnsureChat(alice.ID, bob.ID)

	gif := func(sender int64, file, name string) {
		t.Helper()
		m := &model.Message{ChatID: chat, SenderID: sender, Kind: model.KindGIF, File: file, FileName: name, FileType: "video/mp4"}
		if err := s.AddMessage(m); err != nil {
			t.Fatal(err)
		}
	}
	gif(alice.ID, "f1", "giphy-one")
	gif(alice.ID, "f2", "cat.gif")
	gif(alice.ID, "f1", "giphy-one") // та же гифка ещё раз — в «Недавних» не дублируется
	gif(bob.ID, "f3", "giphy-three")

	recent, err := s.RecentGifs(alice.ID, 10)
	if err != nil || len(recent) != 2 || recent[0].File != "f1" || recent[1].File != "f2" {
		t.Fatalf("недавние GIF Алисы: %d шт., %v", len(recent), err)
	}

	got, err := s.GifByFileName("giphy-three")
	if err != nil || got.File != "f3" {
		t.Errorf("GifByFileName: %+v, %v", got, err)
	}
	if _, err := s.GifByFileName("giphy-none"); !errors.Is(err, ErrNotFound) {
		t.Errorf("несуществующая гифка: ожидали ErrNotFound, получили %v", err)
	}
}

// TestMigrateStickerColumn проверяет, что в таблицу сообщений из прошлой
// версии добавляется колонка sticker, а старые сообщения остаются.
func TestMigrateStickerColumn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	old, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path))
	if err != nil {
		t.Fatal(err)
	}
	_, err = old.Exec(`
		CREATE TABLE messages (
			id INTEGER PRIMARY KEY AUTOINCREMENT, chat_id INTEGER NOT NULL, sender_id INTEGER NOT NULL,
			kind TEXT NOT NULL, body TEXT NOT NULL DEFAULT '', file TEXT NOT NULL DEFAULT '',
			file_name TEXT NOT NULL DEFAULT '', file_type TEXT NOT NULL DEFAULT '',
			file_size INTEGER NOT NULL DEFAULT 0, duration INTEGER NOT NULL DEFAULT 0,
			waveform TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL
		);
		INSERT INTO messages (chat_id, sender_id, kind, body, created_at) VALUES (1, 1, 'text', 'старое', 1);`)
	old.Close()
	if err != nil {
		t.Fatal(err)
	}

	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m, err := s.MessageByID(1)
	if err != nil || m.Text != "старое" || m.Sticker != "" {
		t.Fatalf("старое сообщение после обновления: %+v, %v", m, err)
	}
}
