package storage

// migrate.go — обновление базы, созданной прошлой версией PetWeb.
//
// schema.sql только создаёт то, чего ещё нет (CREATE TABLE IF NOT EXISTS),
// а менять уже существующие таблицы не умеет. Такие изменения описаны
// здесь. Каждое сначала проверяет, нужно ли оно, поэтому migrate спокойно
// вызывается при каждом запуске: на новой или уже обновлённой базе
// она просто ничего не делает.

import (
	"database/sql"
	"fmt"
	"log"
	"time"
)

// migrate применяет к базе все нужные изменения.
// path — путь к файлу базы: рядом с ним кладётся резервная копия.
func migrate(db *sql.DB, path string) error {
	cols, err := tableColumns(db, "users")
	if err != nil {
		return err
	}
	// Тег вместо никнейма. Раньше users.nickname был уникальным именем
	// латиницей, по которому искали людей. Теперь это tag, а nickname —
	// свободное имя для показа. Если таблицы users ещё нет (новая база,
	// её создаст schema.sql) или колонка tag уже есть, делать нечего.
	if len(cols) > 0 && !cols["tag"] {
		if err := backup(db, path); err != nil {
			return fmt.Errorf("резервная копия: %w", err)
		}
		if err := nicknameToTag(db); err != nil {
			return fmt.Errorf("тег вместо никнейма: %w", err)
		}
		log.Println("база обновлена: никнеймы стали тегами")
	}

	// Стикеры в сообщениях: у таблицы messages появилась колонка sticker.
	// ADD COLUMN не трогает уже записанные строки, поэтому резервная
	// копия здесь не нужна.
	msgCols, err := tableColumns(db, "messages")
	if err != nil {
		return err
	}
	if len(msgCols) > 0 && !msgCols["sticker"] {
		if _, err := db.Exec(`ALTER TABLE messages ADD COLUMN sticker TEXT NOT NULL DEFAULT ''`); err != nil {
			return fmt.Errorf("стикеры в сообщениях: %w", err)
		}
		log.Println("база обновлена: в сообщениях можно хранить стикеры")
	}
	return nil
}

// tableColumns возвращает названия колонок таблицы. Пусто — таблицы нет.
// pragma_table_info — встроенная в SQLite «таблица» со списком колонок.
func tableColumns(db *sql.DB, table string) (map[string]bool, error) {
	rows, err := db.Query(`SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cols := make(map[string]bool)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		cols[name] = true
	}
	return cols, rows.Err()
}

// backup сохраняет копию всей базы рядом с ней, например
// data/petweb.db.backup-20261001-153000, — на случай, если после
// обновления что-то пойдёт не так. VACUUM INTO записывает в новый файл
// целостную копию базы.
func backup(db *sql.DB, path string) error {
	dst := path + ".backup-" + time.Now().Format("20060102-150405")
	if _, err := db.Exec(`VACUUM INTO ?`, dst); err != nil {
		return err
	}
	log.Printf("резервная копия базы: %s", dst)
	return nil
}

// nicknameToTag переименовывает старую колонку nickname в tag (вместе
// с ней переезжает и проверка уникальности) и добавляет новую колонку
// nickname — имя для показа, которое сначала равно тегу. Всё в одной
// транзакции: база либо обновится целиком, либо останется как была.
func nicknameToTag(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() // после успешного Commit ничего не делает

	for _, query := range []string{
		`ALTER TABLE users RENAME COLUMN nickname TO tag`,
		`ALTER TABLE users ADD COLUMN nickname TEXT NOT NULL DEFAULT ''`,
		`UPDATE users SET nickname = tag WHERE tag IS NOT NULL`,
	} {
		if _, err := tx.Exec(query); err != nil {
			return err
		}
	}
	return tx.Commit()
}
