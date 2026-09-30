-- Схема базы данных PetWeb.
-- Файл вшивается в бинарник (go:embed) и выполняется при каждом запуске.
-- "IF NOT EXISTS" делает это безопасным: существующие данные не трогаются.

-- Аккаунты. login нужен для входа и никому не показывается,
-- nickname — публичное имя для поиска (NULL, пока профиль не заполнен).
-- COLLATE NOCASE: уникальность и сравнение без учёта регистра,
-- т.е. "Alex" и "alex" — один и тот же ник.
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

-- Активные входы. Храним не сам токен из cookie, а его SHA-256:
-- даже утечка базы не позволит войти под чужой сессией.
-- expires_at — Unix-время окончания сессии.
CREATE TABLE IF NOT EXISTS sessions (
	token_hash TEXT PRIMARY KEY,
	user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	expires_at INTEGER NOT NULL
);

-- Фотографии профиля. ON DELETE CASCADE удалит их вместе с пользователем.
CREATE TABLE IF NOT EXISTS photos (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	filename   TEXT NOT NULL,
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- Индекс для быстрой выборки фото одного пользователя по порядку.
CREATE INDEX IF NOT EXISTS photos_user_idx ON photos(user_id, id);
