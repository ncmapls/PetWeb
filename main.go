// PetWeb — веб-мессенджер в стиле Telegram.
// Этот файл — точка входа: открывает базу, загружает шаблоны,
// регистрирует маршруты и запускает HTTP-сервер.
package main

import (
	"database/sql"
	"embed"
	"html/template"
	"log"
	"net/http"
	"os"
)

// assets содержит HTML-шаблоны и статику (CSS, JS).
// Директива go:embed вшивает эти папки прямо в бинарник при компиляции,
// поэтому для запуска достаточно одного исполняемого файла.
//
//go:embed templates static
var assets embed.FS

const (
	dbPath    = "petweb.db" // файл базы SQLite (создаётся автоматически)
	uploadDir = "uploads"   // папка для аватарок и фотографий пользователей
)

// App хранит общие зависимости всех HTTP-обработчиков.
// Обработчики объявлены как методы App, поэтому получают доступ
// к базе и шаблонам через a.db и a.templates без глобальных переменных.
type App struct {
	db        *sql.DB
	templates map[string]*template.Template // имя страницы -> готовый шаблон
}

// main собирает приложение по шагам и падает с понятной ошибкой,
// если какой-то шаг не удался (нет прав на папку, битая база и т.п.).
func main() {
	db, err := openDB(dbPath)
	if err != nil {
		log.Fatalf("база данных: %v", err)
	}
	defer db.Close()

	if err := os.MkdirAll(uploadDir, 0o755); err != nil {
		log.Fatalf("папка загрузок: %v", err)
	}

	tpls, err := loadTemplates()
	if err != nil {
		log.Fatalf("шаблоны: %v", err)
	}

	app := &App{db: db, templates: tpls}
	app.deleteExpiredSessions()

	// Адрес можно переопределить переменной окружения ADDR, например ADDR=:3000.
	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = ":8080"
	}
	log.Printf("PetWeb запущен: http://localhost%s", addr)
	log.Fatal(http.ListenAndServe(addr, app.routes()))
}
