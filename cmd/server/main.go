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

	"github.com/11DingKing/cotton-field-response/internal/config"
	"github.com/11DingKing/cotton-field-response/internal/database"
	"github.com/11DingKing/cotton-field-response/internal/httpapi"
	"github.com/11DingKing/cotton-field-response/internal/repository"
	"github.com/11DingKing/cotton-field-response/internal/service"
	"github.com/11DingKing/cotton-field-response/internal/worker"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if err := run(logger); err != nil {
		logger.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	rootCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	db, err := database.Open(rootCtx, cfg.DatabasePath)
	if err != nil {
		return err
	}
	defer db.Close()
	store := repository.New(db)
	svc := service.New(store, service.Options{SessionTTL: cfg.SessionTTL,
		ConsultationCapacity: cfg.ConsultationCapacity})
	if _, err := svc.Bootstrap(rootCtx); err != nil {
		return err
	}
	processor := worker.New(store, logger, cfg.WorkerInterval)
	worker.RegisterDefaults(processor, store, worker.LogNotifier{Logger: logger})
	workerErrors := make(chan error, 1)
	go func() {
		workerErrors <- processor.Run(rootCtx)
	}()
	server := &http.Server{Addr: cfg.HTTPAddr, Handler: httpapi.New(svc, db, logger),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
	serverErrors := make(chan error, 1)
	go func() {
		logger.Info("server listening", "address", cfg.HTTPAddr, "database", cfg.DatabasePath)
		serverErrors <- server.ListenAndServe()
	}()
	select {
	case <-rootCtx.Done():
	case err := <-workerErrors:
		if err != nil && !errors.Is(err, context.Canceled) {
			return err
		}
	case err := <-serverErrors:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	return server.Shutdown(shutdownCtx)
}
