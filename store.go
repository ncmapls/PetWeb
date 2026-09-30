package main

// store.go — все SQL-запросы приложения. Обработчики не пишут SQL сами,
// а вызывают эти методы: так запросы лежат в одном месте и их проще менять.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log"
	"strings"
	"time"
)

// errDuplicate возвращается, когда логин или никнейм уже заняты.
var errDuplicate = errors.New("значение уже занято")

// User — пользователь в том виде, в котором он нужен страницам.
// Хэш пароля сюда специально не входит, чтобы случайно не отдать его в шаблон.
type User struct {
	ID        int64
	Login     string
	Nickname  string // пустая строка — профиль ещё не заполнен
	Avatar    string // имя файла в uploads/ или ""
	About     string
	BirthDate string // формат "ГГГГ-ММ-ДД" или ""
}

// HasProfile сообщает, прошёл ли пользователь шаг заполнения профиля.
// Никнейм обязателен, поэтому его наличие и есть признак готового профиля.
func (u *User) HasProfile() bool { return u.Nickname != "" }

// Photo — одна фотография в галерее профиля.
type Photo struct {
	ID       int64
	UserID   int64
	Filename string
}

// userColumns — общий список колонок для всех SELECT по пользователям.
// Таблица users везде используется под псевдонимом "u".
// COALESCE превращает NULL-никнейм в "", чтобы его можно было сканировать в string.
const userColumns = "u.id, u.login, COALESCE(u.nickname, ''), u.avatar, u.about, u.birth_date"

// rowScanner — общий интерфейс *sql.Row и *sql.Rows,
// чтобы scanUser работал и с одной строкой, и со списком.
type rowScanner interface {
	Scan(dest ...any) error
}

// scanUser читает колонки userColumns в структуру User (порядок важен!).
func scanUser(r rowScanner) (*User, error) {
	u := &User{}
	if err := r.Scan(&u.ID, &u.Login, &u.Nickname, &u.Avatar, &u.About, &u.BirthDate); err != nil {
		return nil, err
	}
	return u, nil
}

// isUniqueViolation распознаёт ошибку SQLite о нарушении UNIQUE.
func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

// ---------- Пользователи ----------

// createUser создаёт аккаунт и возвращает его id.
// Занятость логина проверяет сама база (UNIQUE), а не отдельный SELECT:
// так не бывает гонки, когда двое одновременно регистрируют один логин.
func (a *App) createUser(login, passwordHash string) (int64, error) {
	res, err := a.db.Exec(`INSERT INTO users (login, password_hash) VALUES (?, ?)`, login, passwordHash)
	if isUniqueViolation(err) {
		return 0, errDuplicate
	}
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// credentialsByLogin возвращает id и хэш пароля для проверки при входе.
// Если логина нет, вернётся sql.ErrNoRows.
func (a *App) credentialsByLogin(login string) (id int64, hash string, err error) {
	err = a.db.QueryRow(`SELECT id, password_hash FROM users WHERE login = ?`, login).Scan(&id, &hash)
	return id, hash, err
}

// userByNickname ищет пользователя по точному никнейму (без учёта регистра).
func (a *App) userByNickname(nickname string) (*User, error) {
	return scanUser(a.db.QueryRow(`SELECT `+userColumns+` FROM users u WHERE u.nickname = ?`, nickname))
}

// updateProfile сохраняет редактируемые поля профиля.
// Если никнейм занят другим пользователем, вернёт errDuplicate.
func (a *App) updateProfile(u *User) error {
	_, err := a.db.Exec(
		`UPDATE users SET nickname = ?, avatar = ?, about = ?, birth_date = ? WHERE id = ?`,
		u.Nickname, u.Avatar, u.About, u.BirthDate, u.ID,
	)
	if isUniqueViolation(err) {
		return errDuplicate
	}
	return err
}

// escapeLike экранирует спецсимволы LIKE (% и _), чтобы запрос "a_b"
// искал именно подстроку "a_b", а не "a" + любой символ + "b".
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// searchUsers ищет пользователей, в никнейме которых есть query.
// Сортировка: сначала ники, которые НАЧИНАЮТСЯ с запроса, затем остальные
// по алфавиту. Сам ищущий (excludeID) в выдачу не попадает.
func (a *App) searchUsers(query string, excludeID int64, limit int) ([]*User, error) {
	q := escapeLike(query)
	rows, err := a.db.Query(`
		SELECT `+userColumns+` FROM users u
		WHERE u.nickname LIKE ? ESCAPE '\' AND u.id <> ?
		ORDER BY (u.nickname LIKE ? ESCAPE '\') DESC, u.nickname
		LIMIT ?`,
		"%"+q+"%", excludeID, q+"%", limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var users []*User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

// ---------- Сессии ----------

// sessionTTL — сколько живёт вход без повторного ввода пароля.
const sessionTTL = 30 * 24 * time.Hour

// hashToken превращает токен из cookie в ключ для таблицы sessions.
func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// createSession генерирует случайный токен (256 бит), сохраняет его хэш
// и возвращает сам токен — он уйдёт пользователю в cookie.
func (a *App) createSession(userID int64) (string, error) {
	token, err := randomHex(32)
	if err != nil {
		return "", err
	}
	_, err = a.db.Exec(
		`INSERT INTO sessions (token_hash, user_id, expires_at) VALUES (?, ?, ?)`,
		hashToken(token), userID, time.Now().Add(sessionTTL).Unix(),
	)
	return token, err
}

// userBySession находит владельца непросроченной сессии по токену из cookie.
func (a *App) userBySession(token string) (*User, error) {
	return scanUser(a.db.QueryRow(`
		SELECT `+userColumns+` FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = ? AND s.expires_at > ?`,
		hashToken(token), time.Now().Unix(),
	))
}

// deleteSession завершает сессию (выход из аккаунта).
func (a *App) deleteSession(token string) error {
	_, err := a.db.Exec(`DELETE FROM sessions WHERE token_hash = ?`, hashToken(token))
	return err
}

// deleteExpiredSessions чистит просроченные сессии; вызывается при старте.
func (a *App) deleteExpiredSessions() {
	if _, err := a.db.Exec(`DELETE FROM sessions WHERE expires_at <= ?`, time.Now().Unix()); err != nil {
		log.Printf("очистка сессий: %v", err)
	}
}

// ---------- Фотографии ----------

// addPhoto добавляет запись о загруженной фотографии.
func (a *App) addPhoto(userID int64, filename string) error {
	_, err := a.db.Exec(`INSERT INTO photos (user_id, filename) VALUES (?, ?)`, userID, filename)
	return err
}

// photosByUser возвращает фотографии пользователя, новые — первыми.
func (a *App) photosByUser(userID int64) ([]Photo, error) {
	rows, err := a.db.Query(`SELECT id, user_id, filename FROM photos WHERE user_id = ? ORDER BY id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var photos []Photo
	for rows.Next() {
		var p Photo
		if err := rows.Scan(&p.ID, &p.UserID, &p.Filename); err != nil {
			return nil, err
		}
		photos = append(photos, p)
	}
	return photos, rows.Err()
}

// photoByID нужен при удалении: чтобы проверить владельца и узнать имя файла.
func (a *App) photoByID(id int64) (*Photo, error) {
	p := &Photo{}
	err := a.db.QueryRow(`SELECT id, user_id, filename FROM photos WHERE id = ?`, id).Scan(&p.ID, &p.UserID, &p.Filename)
	if err != nil {
		return nil, err
	}
	return p, nil
}

// deletePhoto удаляет запись о фотографии (сам файл удаляет вызывающий код).
func (a *App) deletePhoto(id int64) error {
	_, err := a.db.Exec(`DELETE FROM photos WHERE id = ?`, id)
	return err
}
