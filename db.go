package main

import (
	"database/sql"
	"fmt"

	_ "modernc.org/sqlite" // драйвер SQLite на чистом Go: не нужен gcc/cgo
)

// schema — структура базы данных.
// "IF NOT EXISTS" делает её идемпотентной: схему можно безопасно
// применять при каждом запуске, существующие данные не трогаются.
//
//   - users    — аккаунты. login нужен для входа и никому не показывается,
//     nickname — публичное имя для поиска (NULL, пока профиль не заполнен).
//     COLLATE NOCASE делает уникальность и сравнение без учёта регистра,
//     т.е. "Alex" и "alex" считаются одним и тем же ником.
//   - sessions — активные входы. Храним не сам токен из cookie, а его
//     SHA-256: даже утечка базы не позволит войти под чужой сессией.
//   - photos   — фотографии профиля. ON DELETE CASCADE удалит
//     сессии и фото вместе с пользователем.
const schema = `
CREATE TABLE IF NOT EXISTS users (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	login         TEXT NOT NULL UNIQUE COLLATE NOCASE,
	password_hash TEXT NOT NULL,
	nickname      TEXT UNIQUE COLLATE NOCASE,
	avatar        TEXT NOT NULL DEFAULT '',
	about         TEXT NOT NULL DEFAULT '',
	birth_date    TEXT NOT NULL DEFAULT '',
	created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS sessions (
	token_hash TEXT PRIMARY KEY,
	user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	expires_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS photos (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	filename   TEXT NOT NULL,
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS photos_user_idx ON photos(user_id, id);
`

// openDB открывает (или создаёт) файл базы и применяет схему.
// Параметры _pragma в строке подключения:
//   - foreign_keys(1)   — включает проверку внешних ключей и CASCADE;
//   - journal_mode(WAL) — чтение не блокируется записью, быстрее под нагрузкой;
//   - busy_timeout(5000) — при занятой базе ждать до 5 с, а не падать сразу.
func openDB(path string) (*sql.DB, error) {
	dsn := "file:" + path + "?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("применение схемы: %w", err)
	}
	return db, nil
}
