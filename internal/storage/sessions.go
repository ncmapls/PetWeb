package storage

// sessions.go — сессии входа. Токен сессии лежит у пользователя в cookie,
// а в базе хранится только его SHA-256 хэш.

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/ncmapls/PetWeb/internal/model"
)

// SessionTTL — сколько живёт вход без повторного ввода пароля.
const SessionTTL = 30 * 24 * time.Hour

// hashToken превращает токен из cookie в ключ для таблицы sessions.
func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// CreateSession создаёт сессию и возвращает её токен для cookie.
// rand.Text() — 128 криптостойких случайных бит в виде строки:
// угадать такой токен практически невозможно.
func (s *Store) CreateSession(userID int64) (string, error) {
	token := rand.Text()
	_, err := s.db.Exec(
		`INSERT INTO sessions (token_hash, user_id, expires_at) VALUES (?, ?, ?)`,
		hashToken(token), userID, time.Now().Add(SessionTTL).Unix(),
	)
	if err != nil {
		return "", err
	}
	return token, nil
}

// UserBySession находит владельца непросроченной сессии по токену из cookie.
// Нет такой сессии или она истекла — ErrNotFound.
func (s *Store) UserBySession(token string) (*model.User, error) {
	return scanUser(s.db.QueryRow(`
		SELECT `+userColumns+` FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = ? AND s.expires_at > ?`,
		hashToken(token), time.Now().Unix(),
	))
}

// DeleteSession завершает сессию (выход из аккаунта).
func (s *Store) DeleteSession(token string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE token_hash = ?`, hashToken(token))
	return err
}

// DeleteExpiredSessions удаляет просроченные сессии (вызывается при старте).
func (s *Store) DeleteExpiredSessions() error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE expires_at <= ?`, time.Now().Unix())
	return err
}
