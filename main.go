// PetWeb — веб-мессенджер. Этот файл — точка входа (запуск: go run .).
//
// Здесь только «сборка» приложения из частей: читаем настройки,
// открываем базу и хранилища файлов, загружаем шаблоны и запускаем
// HTTP-сервер. Вся логика живёт в пакетах internal/.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ncmapls/PetWeb/internal/attach"
	"github.com/ncmapls/PetWeb/internal/config"
	"github.com/ncmapls/PetWeb/internal/giphy"
	"github.com/ncmapls/PetWeb/internal/media"
	"github.com/ncmapls/PetWeb/internal/server"
	"github.com/ncmapls/PetWeb/internal/storage"
	"github.com/ncmapls/PetWeb/internal/view"
	"github.com/ncmapls/PetWeb/web"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run собирает и запускает приложение, а по Ctrl+C корректно его
// останавливает. Код вынесен из main, чтобы все defer (например,
// закрытие базы) точно выполнились: log.Fatal завершает программу
// сразу, не вызывая defer.

func run() error {
	cfg := config.Load()

	store, err := storage.Open(cfg.DBPath)
	if err != nil {
		return fmt.Errorf("база данных: %w", err)
	}
	defer store.Close()
	if err := store.DeleteExpiredSessions(); err != nil {
		log.Printf("очистка сессий: %v", err)
	}

	images, err := media.New(cfg.UploadDir)
	if err != nil {
		return fmt.Errorf("папка загрузок: %w", err)
	}

	files, err := attach.New(cfg.FilesDir)
	if err != nil {
		return fmt.Errorf("папка файлов из чатов: %w", err)
	}

	gifs, err := giphy.New(cfg.GiphyKey, cfg.GiphyURL, cfg.GiphyLimit)
	if err != nil {
		return fmt.Errorf("GIPHY: %w", err)
	}
	if !gifs.Enabled() {
		log.Println("поиск GIF выключен: чтобы включить, задайте ключ GIPHY_API_KEY (см. README)")
	}

	views, err := view.New(web.Templates)
	if err != nil {
		return fmt.Errorf("шаблоны: %w", err)
	}

	app, err := server.New(store, images, files, gifs, views, web.Static, server.Options{RealIPHeader: cfg.RealIPHeader})
	if err != nil {
		return fmt.Errorf("сервер: %w", err)
	}
	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           app.Handler(),
		ReadHeaderTimeout: 10 * time.Second, // не даём «медленным» клиентам держать соединения вечно
		IdleTimeout:       2 * time.Minute,  // закрываем соединения, по которым давно ничего не просили
		MaxHeaderBytes:    64 << 10,         // заголовки запроса — не больше 64 КБ (обычно это пара КБ)
	}
	// Открытые вкладки держат с сервером «вечные» соединения /events.
	// Shutdown ждёт, пока все соединения освободятся, поэтому при
	// остановке просим эти потоки завершиться сразу.
	srv.RegisterOnShutdown(app.Close)

	// ctx отменится, когда придёт Ctrl+C (SIGINT) или SIGTERM.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Сервер работает в отдельной горутине, а run ждёт либо ошибку
	// запуска (например, порт занят), либо сигнал остановки.
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Printf("PetWeb запущен: http://localhost%s", cfg.Addr)

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}

	// Корректная остановка: новые соединения не принимаются,
	// а текущим запросам даётся до 5 секунд, чтобы завершиться.
	log.Println("Останавливаю сервер…")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
