package storage

// users.go — запросы к таблице users: регистрация, профиль, поиск.

import (
	"strings"

	"github.com/ncmapls/PetWeb/internal/model"
)

// CreateUser создаёт аккаунт и возвращает его id.
// Занятость логина проверяет сама база (UNIQUE), а не отдельный SELECT:
// так не бывает гонки, когда двое одновременно регистрируют один логин.
func (s *Store) CreateUser(login, passwordHash string) (int64, error) {
	res, err := s.db.Exec(`INSERT INTO users (login, password_hash) VALUES (?, ?)`, login, passwordHash)
	if isUniqueViolation(err) {
		return 0, ErrDuplicate
	}
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// CredentialsByLogin возвращает id и хэш пароля для проверки при входе.
// Если логина нет — ErrNotFound.
func (s *Store) CredentialsByLogin(login string) (id int64, passwordHash string, err error) {
	err = s.db.QueryRow(`SELECT id, password_hash FROM users WHERE login = ?`, login).Scan(&id, &passwordHash)
	return id, passwordHash, notFound(err)
}

// UserByTag ищет пользователя по точному тегу (без учёта регистра).
func (s *Store) UserByTag(tag string) (*model.User, error) {
	return scanUser(s.db.QueryRow(`SELECT `+userColumns+` FROM users u WHERE u.tag = ?`, tag))
}

// UpdateProfile сохраняет редактируемые поля профиля.
// Если тег занят другим пользователем — ErrDuplicate. Одинаковые
// никнеймы — можно: это просто имя для показа.
// NULLIF в запросе сохраняет пустой тег как NULL: UNIQUE не считает
// NULL одинаковыми, а пустые строки считал бы.
func (s *Store) UpdateProfile(u *model.User) error {
	_, err := s.db.Exec(
		`UPDATE users SET tag = NULLIF(?, ''), nickname = ?, avatar = ?, about = ?, birth_date = ? WHERE id = ?`,
		u.Tag, u.Nickname, u.Avatar, u.About, u.BirthDate, u.ID,
	)
	if isUniqueViolation(err) {
		return ErrDuplicate
	}
	return err
}

// SearchUsers ищет пользователей, в теге которых есть query. Никнейм
// в поиске не участвует — как в Telegram, людей находят по @тегу.
// Сначала идут теги, которые НАЧИНАЮТСЯ с запроса, затем остальные
// по алфавиту. Сам ищущий (excludeID) в выдачу не попадает.
func (s *Store) SearchUsers(query string, excludeID int64, limit int) ([]*model.User, error) {
	q := escapeLike(query)
	rows, err := s.db.Query(`
		SELECT `+userColumns+` FROM users u
		WHERE u.tag LIKE ? ESCAPE '\' AND u.id <> ?
		ORDER BY (u.tag LIKE ? ESCAPE '\') DESC, u.tag
		LIMIT ?`,
		"%"+q+"%", excludeID, q+"%", limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var users []*model.User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

// escapeLike экранирует спецсимволы LIKE (% и _), чтобы запрос "a_b"
// искал именно подстроку "a_b", а не "a" + любой символ + "b".
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}
