// Package storage — работа с базой данных SQLite: схема таблиц и все
// SQL-запросы приложения. Остальной код не пишет SQL сам, а вызывает
// методы Store: так запросы лежат в одном месте и их проще менять.
//
// Запросы разложены по файлам: users.go, sessions.go, photos.go,
// chats.go (чаты и список чатов), messages.go (сообщения).
package storage

import (
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // драйвер SQLite на чистом Go: не нужен gcc/cgo

	"github.com/ncmapls/PetWeb/internal/model"
)

// schema — содержимое schema.sql, вшитое в бинарник при компиляции.
//
//go:embed schema.sql
var schema string

var (
	// ErrNotFound — запись не найдена.
	ErrNotFound = errors.New("не найдено")
	// ErrDuplicate — логин или тег уже заняты.
	ErrDuplicate = errors.New("значение уже занято")
)

// Store — подключение к базе. Все запросы — его методы.
type Store struct {
	db *sql.DB
}

// Open открывает (или создаёт) файл базы, обновляет базу от прошлых
// версий PetWeb (migrate.go) и применяет схему.
// Папка для файла создаётся автоматически.
//
// Параметры _pragma в строке подключения:
//   - foreign_keys(1)    — включает проверку внешних ключей и ON DELETE CASCADE;
//   - journal_mode(WAL)  — чтение не блокируется записью, работает быстрее;
//   - busy_timeout(5000) — если база занята, ждать до 5 с, а не падать сразу.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	// ToSlash: в строке подключения SQLite ожидает прямые слэши
	// даже на Windows ("data/petweb.db", а не "data\petweb.db").
	dsn := "file:" + filepath.ToSlash(path) +
		"?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// Сначала обновляем старые таблицы, потом создаём недостающие:
	// схема рассчитана уже на новый вид таблиц.
	if err := migrate(db, path); err != nil {
		db.Close()
		return nil, fmt.Errorf("обновление базы: %w", err)
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("применение схемы: %w", err)
	}
	return &Store{db: db}, nil
}

// Close закрывает базу. При этом SQLite переносит изменения
// из журнала (файл -wal) в основной файл базы.
func (s *Store) Close() error { return s.db.Close() }

// ---------- Общие помощники ----------

// userColumns — общий список колонок для всех SELECT по пользователям.
// Таблица users везде используется под псевдонимом "u".
// COALESCE превращает NULL-тег в "", чтобы его можно было прочитать в string.
const userColumns = "u.id, u.login, COALESCE(u.tag, ''), u.nickname, u.avatar, u.about, u.birth_date"

// rowScanner — общий интерфейс *sql.Row и *sql.Rows, чтобы scanUser
// работал и с одной строкой, и со списком.
type rowScanner interface {
	Scan(dest ...any) error
}

// userFields — куда читать колонки userColumns (порядок важен!).
// Отдельная функция нужна, чтобы читать пользователя и вместе
// с другими данными в одной строке (см. список чатов в chats.go).
func userFields(u *model.User) []any {
	return []any{&u.ID, &u.Login, &u.Tag, &u.Nickname, &u.Avatar, &u.About, &u.BirthDate}
}

// scanUser читает колонки userColumns в model.User.
func scanUser(r rowScanner) (*model.User, error) {
	u := &model.User{}
	if err := r.Scan(userFields(u)...); err != nil {
		return nil, notFound(err)
	}
	return u, nil
}

// unixTime читает время, которое хранится в базе числом секунд
// (Unix-время), сразу в time.Time. Он реализует интерфейс sql.Scanner:
// Scan вызывает его метод Scan со значением из базы.
type unixTime struct{ t *time.Time }

func (u unixTime) Scan(src any) error {
	n, ok := src.(int64)
	if !ok {
		return fmt.Errorf("ожидали Unix-время, получили %T", src)
	}
	*u.t = time.Unix(n, 0)
	return nil
}

// notFound заменяет sql.ErrNoRows на ErrNotFound, чтобы остальному
// коду не нужно было знать про database/sql.
func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// isUniqueViolation распознаёт ошибку SQLite о нарушении UNIQUE.
func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}
