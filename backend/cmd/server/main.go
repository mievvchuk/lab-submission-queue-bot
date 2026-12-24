// Команда server запускає HTTP API, Mini App і Telegram-бота в одному процесі.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/config"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/diagnostics"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/notifications"
)

const shutdownTimeout = 15 * time.Second

func main() {
	if err := run(); err != nil {
		slog.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel})))

	base, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer base.Close()

	if cfg.MigrateOnStart {
		if err := base.Migrate(ctx); err != nil {
			return fmt.Errorf("migrate: %w", err)
		}
	}
	if cfg.BotMode != config.BotDisabled {
		slog.SetDefault(slog.New(diagnostics.New(slog.Default().Handler(), tellOwner(base, cfg.OwnerID),
			cfg.BotToken, cfg.DatabaseURL, cfg.WebhookSecret, cfg.AlertsToken, cfg.LoginSecret, cfg.Recognition.Key)))
	}
	app, err := build(ctx, cfg, base)
	if err != nil {
		return err
	}
	server := &http.Server{
		Addr:              net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port)),
		Handler:           app.handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	server.RegisterOnShutdown(app.events.Close)

	var workers sync.WaitGroup
	defer workers.Wait()
	background, cancel := context.WithCancel(ctx)
	defer cancel()
	app.start(background, cfg, &workers)
	return serve(ctx, server)
}

func tellOwner(base *database.DB, ownerID int64) diagnostics.Report {
	return func(ctx context.Context, key, body string) error {
		return notifications.Queue(ctx, base.Queries, notifications.Message{TelegramID: ownerID, Key: key, Body: body})
	}
}

// serve працює до сигналу завершення, а тоді дає активним запитам закінчитися.
func serve(ctx context.Context, server *http.Server) error {
	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	slog.Info("server started", "address", server.Addr)

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	slog.Info("server is shutting down")
	shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	return server.Shutdown(shutdown)
}
