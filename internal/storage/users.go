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

// UserByNickname ищет пользователя по точному никнейму (без учёта регистра).
func (s *Store) UserByNickname(nickname string) (*model.User, error) {
	return scanUser(s.db.QueryRow(`SELECT `+userColumns+` FROM users u WHERE u.nickname = ?`, nickname))
}

// UpdateProfile сохраняет редактируемые поля профиля.
// Если никнейм занят другим пользователем — ErrDuplicate.
func (s *Store) UpdateProfile(u *model.User) error {
	_, err := s.db.Exec(
		`UPDATE users SET nickname = ?, avatar = ?, about = ?, birth_date = ? WHERE id = ?`,
		u.Nickname, u.Avatar, u.About, u.BirthDate, u.ID,
	)
	if isUniqueViolation(err) {
		return ErrDuplicate
	}
	return err
}

// SearchUsers ищет пользователей, в никнейме которых есть query.
// Сначала идут ники, которые НАЧИНАЮТСЯ с запроса, затем остальные
// по алфавиту. Сам ищущий (excludeID) в выдачу не попадает.
func (s *Store) SearchUsers(query string, excludeID int64, limit int) ([]*model.User, error) {
	q := escapeLike(query)
	rows, err := s.db.Query(`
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
