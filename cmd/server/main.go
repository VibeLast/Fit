package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"workout-assistant/internal/bot"
	"workout-assistant/internal/config"
	"workout-assistant/internal/httpapi"
	"workout-assistant/internal/store"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(log); err != nil {
		log.Error("Сервис завершился", "error", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.Load(".env")
	if err != nil {
		return err
	}
	if cfg.Env == "prod" {
		info, err := os.Stat(filepath.Join(cfg.WebDir, "index.html"))
		if err != nil || !info.Mode().IsRegular() {
			return errors.New("статический фронтенд не собран в WEB_DIST_DIR")
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	db, err := store.Open(ctx, cfg.DBPath, cfg.AdminID, cfg.Location)
	if err != nil {
		return fmt.Errorf("открытие SQLite: %w", err)
	}
	defer db.Close()
	listener, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return err
	}
	defer listener.Close()

	botDone := make(chan struct{})
	if cfg.Origin != "" {
		client, err := bot.New(cfg, db, log)
		if err != nil {
			return err
		}
		go func() {
			defer close(botDone)
			client.Start(ctx)
		}()
	} else {
		close(botDone)
	}
	server := &http.Server{
		Handler:           httpapi.New(cfg, db, log).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      40 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    32 << 10,
	}
	serveDone := make(chan error, 1)
	go func() { serveDone <- server.Serve(listener) }()
	log.Info("HTTP запущен", "addr", listener.Addr(), "env", cfg.Env)
	var serveErr error
	select {
	case <-ctx.Done():
	case serveErr = <-serveDone:
		stop()
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdown); err != nil {
		_ = server.Close()
		return err
	}
	select {
	case <-botDone:
	case <-shutdown.Done():
		return shutdown.Err()
	}
	if errors.Is(serveErr, http.ErrServerClosed) {
		return nil
	}
	return serveErr
}
