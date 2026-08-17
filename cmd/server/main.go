package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"patrolstation/internal/config"
	"patrolstation/internal/httpapi"
	"patrolstation/internal/service"
	"patrolstation/internal/store"
	"patrolstation/internal/worker"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	cfg := config.Default()

	st := store.New(cfg.DataFile)
	notifier := service.NewLoggingNotifier(logger)
	svc := service.New(st, notifier, time.Now, cfg.FirePoachingSLA, cfg.NormalReviewSLA)

	wkr := worker.New(svc, cfg.EscalationInterval, cfg.SyncInterval, logger)
	wkr.Start()
	defer wkr.Stop()

	handler := httpapi.New(svc, logger)
	server := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      handler.Router(),
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		logger.Info("patrol station service starting", "port", cfg.Port)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server error", "error", err)
			os.Exit(1)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	logger.Info("shutdown signal received")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		logger.Error("graceful shutdown failed", "error", err)
	}
	if err := svc.Persist(); err != nil {
		logger.Error("persistence failed", "error", err)
	}
	logger.Info("service stopped")
}
