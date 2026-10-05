-- Схема базы данных PetWeb.
-- Файл вшивается в бинарник (go:embed) и выполняется при каждом запуске.
-- "IF NOT EXISTS" делает это безопасным: существующие данные не трогаются.
-- Изменения в таблицах, которые уже есть в старых базах, делает migrate.go.

-- Аккаунты. login нужен для входа и никому не показывается.
-- tag — уникальный @тег, как username в Telegram: по нему ищут людей,
-- он же в адресах профиля и чата (NULL, пока профиль не заполнен).
-- nickname — имя для показа: любое и не обязательно уникальное.
-- COLLATE NOCASE: уникальность и сравнение без учёта регистра,
-- т.е. "Alex" и "alex" — один и тот же логин или тег.
CREATE TABLE IF NOT EXISTS users (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	login         TEXT NOT NULL UNIQUE COLLATE NOCASE,
	password_hash TEXT NOT NULL,
	tag           TEXT UNIQUE COLLATE NOCASE,
	nickname      TEXT NOT NULL DEFAULT '',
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

-- ---------- Чаты ----------

-- Чаты. Пока только личные — на двоих. pair — ключ пары участников
-- "меньший_id:больший_id": UNIQUE не даёт завести второй чат с тем же
-- человеком, даже если оба одновременно напишут друг другу первыми.
-- У будущих групповых чатов pair будет NULL (NULL в UNIQUE не мешает).
CREATE TABLE IF NOT EXISTS chats (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	pair       TEXT UNIQUE,
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- Участники чатов. last_read — id последнего прочитанного сообщения:
-- по нему считаются непрочитанные и ставятся «две галочки».
CREATE TABLE IF NOT EXISTS chat_members (
	chat_id   INTEGER NOT NULL REFERENCES chats(id) ON DELETE CASCADE,
	user_id   INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	last_read INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (chat_id, user_id)
);

-- Индекс для списка чатов пользователя.
CREATE INDEX IF NOT EXISTS chat_members_user_idx ON chat_members(user_id);

-- Сообщения. kind — вид: text, photo, video, gif, voice, circle, sticker, file.
-- Поля file* заполнены у сообщений с файлом: сам файл хранит пакет
-- attach, а здесь его имя на диске, исходное имя, тип и размер.
-- duration и waveform — длительность и «волна» голосовых и кружков.
-- sticker — ссылка на стикер: "cat/hello" или "u/<файл>".
-- created_at — Unix-время (секунды): его удобно сравнивать и сортировать.
CREATE TABLE IF NOT EXISTS messages (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	chat_id    INTEGER NOT NULL REFERENCES chats(id) ON DELETE CASCADE,
	sender_id  INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	kind       TEXT    NOT NULL,
	body       TEXT    NOT NULL DEFAULT '',
	file       TEXT    NOT NULL DEFAULT '',
	file_name  TEXT    NOT NULL DEFAULT '',
	file_type  TEXT    NOT NULL DEFAULT '',
	file_size  INTEGER NOT NULL DEFAULT 0,
	duration   INTEGER NOT NULL DEFAULT 0,
	waveform   TEXT    NOT NULL DEFAULT '',
	sticker    TEXT    NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);

-- Индекс для истории чата: сообщения одного чата по порядку.
CREATE INDEX IF NOT EXISTS messages_chat_idx ON messages(chat_id, id);

-- Индекс для «Недавних GIF»: какие гифки человек уже отправлял.
CREATE INDEX IF NOT EXISTS messages_kind_idx ON messages(kind, sender_id);

-- ---------- Стикеры ----------

-- Свои стикеры: какие картинки человек добавил в свой набор. Сама
-- картинка лежит в хранилище media (как аватары), здесь — только «чья».
-- UNIQUE не даёт добавить одну и ту же картинку в набор дважды.
CREATE TABLE IF NOT EXISTS stickers (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	file       TEXT NOT NULL,
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
	UNIQUE (user_id, file)
);

-- ---------- Секретные ключи ----------

-- Ключи, которыми сервер подписывает свои cookie (например, «с этого
-- браузера уже входили»). Ключ создаётся случайным при первом запуске
-- и дальше не меняется: подписи остаются верными после перезапуска.
CREATE TABLE IF NOT EXISTS secrets (
	name  TEXT PRIMARY KEY,
	value BLOB NOT NULL
);
