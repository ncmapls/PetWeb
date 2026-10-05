package storage

// secrets.go — постоянные секретные ключи сервера.

import "crypto/rand"

// Secret возвращает секретный ключ name — 32 случайных байта.
// При первом обращении ключ создаётся и сохраняется в базе, потом
// всегда возвращается тот же. INSERT OR IGNORE ничего не делает, если
// ключ уже есть, поэтому два одновременных первых вызова не поссорятся.
func (s *Store) Secret(name string) ([]byte, error) {
	key := make([]byte, 32)
	rand.Read(key) // в Go 1.24+ rand.Read не возвращает ошибок
	if _, err := s.db.Exec(`INSERT OR IGNORE INTO secrets (name, value) VALUES (?, ?)`, name, key); err != nil {
		return nil, err
	}
	var value []byte
	if err := s.db.QueryRow(`SELECT value FROM secrets WHERE name = ?`, name).Scan(&value); err != nil {
		return nil, err
	}
	return value, nil
}
