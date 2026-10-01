package storage

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/ncmapls/PetWeb/internal/model"
)

// TestMigrateNicknameToTag проверяет обновление базы прошлой версии:
// старый уникальный nickname становится тегом, а никнейм для показа
// сначала равен ему. Рядом с базой появляется резервная копия.
func TestMigrateNicknameToTag(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")

	// База в том виде, в каком её создавала прошлая версия PetWeb.
	old, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path))
	if err != nil {
		t.Fatal(err)
	}
	_, err = old.Exec(`
		CREATE TABLE users (
			id            INTEGER PRIMARY KEY AUTOINCREMENT,
			login         TEXT NOT NULL UNIQUE COLLATE NOCASE,
			password_hash TEXT NOT NULL,
			nickname      TEXT UNIQUE COLLATE NOCASE,
			avatar        TEXT NOT NULL DEFAULT '',
			about         TEXT NOT NULL DEFAULT '',
			birth_date    TEXT NOT NULL DEFAULT '',
			created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		);
		INSERT INTO users (login, password_hash, nickname) VALUES ('alice', 'hash', 'Alice_W');
		INSERT INTO users (login, password_hash) VALUES ('newbie', 'hash');`)
	old.Close()
	if err != nil {
		t.Fatal(err)
	}

	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	alice, err := s.UserByTag("alice_w")
	if err != nil || alice.Tag != "Alice_W" || alice.Nickname != "Alice_W" {
		t.Fatalf("после обновления: %+v, %v", alice, err)
	}
	// Кто не успел заполнить профиль, так и остался без тега.
	var tag sql.NullString
	if err := s.db.QueryRow(`SELECT tag FROM users WHERE login = 'newbie'`).Scan(&tag); err != nil || tag.Valid {
		t.Errorf("у пользователя без профиля тег должен быть NULL: %v, %v", tag, err)
	}
	// Уникальность тега переехала вместе с колонкой.
	newbieID, _, _ := s.CredentialsByLogin("newbie")
	err = s.UpdateProfile(&model.User{ID: newbieID, Tag: "ALICE_W", Nickname: "Новичок"})
	if !errors.Is(err, ErrDuplicate) {
		t.Errorf("занятый тег после обновления: ожидали ErrDuplicate, получили %v", err)
	}
	s.Close()

	backups, _ := filepath.Glob(path + ".backup-*")
	if len(backups) != 1 {
		t.Fatalf("ожидали одну резервную копию, нашли %v", backups)
	}

	// Повторный запуск ничего не ломает и новую копию не делает.
	s, err = Open(path)
	if err != nil {
		t.Fatalf("повторное открытие: %v", err)
	}
	s.Close()
	if again, _ := filepath.Glob(path + ".backup-*"); len(again) != 1 {
		t.Errorf("при повторном запуске появилась лишняя копия: %v", again)
	}
}
