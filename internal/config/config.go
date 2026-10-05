// Package config читает настройки приложения из переменных окружения.
// Если переменная не задана, берётся значение по умолчанию, поэтому
// для обычного запуска ничего настраивать не нужно.
package config

import (
	"os"
	"path/filepath"
	"strconv"
)

// Config — все настройки PetWeb.
type Config struct {
	Addr         string // адрес HTTP-сервера, переменная ADDR (по умолчанию ":8080")
	DBPath       string // файл базы SQLite, переменная DB_PATH (по умолчанию "data/petweb.db")
	UploadDir    string // папка для картинок профилей, переменная UPLOAD_DIR (по умолчанию "data/uploads")
	FilesDir     string // папка для файлов из чатов, переменная FILES_DIR (по умолчанию "data/files")
	GiphyKey     string // ключ GIPHY API для поиска GIF, переменная GIPHY_API_KEY ("" — поиск выключен)
	GiphyURL     string // адрес GIPHY API, переменная GIPHY_API_URL ("" — настоящий GIPHY; меняют для тестов)
	GiphyLimit   int    // сколько запросов в час можно к GIPHY, переменная GIPHY_LIMIT (0 — 100, как у бесплатного ключа)
	RealIPHeader string // заголовок с IP клиента от прокси, переменная REAL_IP_HEADER ("" — прокси нет)
}

// Load собирает настройки из переменных окружения.
func Load() Config {
	limit, _ := strconv.Atoi(os.Getenv("GIPHY_LIMIT")) // не число — 0, то есть значение по умолчанию
	return Config{
		Addr:         env("ADDR", ":8080"),
		DBPath:       env("DB_PATH", filepath.Join("data", "petweb.db")),
		UploadDir:    env("UPLOAD_DIR", filepath.Join("data", "uploads")),
		FilesDir:     env("FILES_DIR", filepath.Join("data", "files")),
		GiphyKey:     os.Getenv("GIPHY_API_KEY"),
		GiphyURL:     os.Getenv("GIPHY_API_URL"),
		GiphyLimit:   limit,
		RealIPHeader: os.Getenv("REAL_IP_HEADER"),
	}
}

// env возвращает значение переменной окружения key или fallback, если она пустая.
func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
