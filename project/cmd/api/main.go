package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/jmoiron/sqlx"

	_ "order_service/docs"
	"order_service/internal/config"
	"order_service/internal/handler"
	"order_service/internal/repository/postgres"
	"order_service/internal/service"
	"order_service/internal/worker"
)

// @title Orders API
// @version 1.0
// @description Backend-сервис заказов на Go
// @BasePath /
func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	cfg, err := config.Load()
	if err != nil {
		logger.Error("load config", "error", err.Error())
		os.Exit(1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), cfg.Database.ConnectTimeout)
	db, err := sqlx.ConnectContext(ctx, "pgx", cfg.Database.URL)
	cancel()
	if err != nil {
		logger.Error("connect to database", slog.String("error", err.Error()))
		os.Exit(1)
	}
	db.SetMaxOpenConns(cfg.Database.MaxOpenConns)
	db.SetMaxIdleConns(cfg.Database.MaxIdleConns)
	db.SetConnMaxLifetime(cfg.Database.ConnMaxLifetime)
	db.SetConnMaxIdleTime(cfg.Database.ConnMaxIdleTime)

	workerCtx, cancelWorkers := context.WithCancel(context.Background())
	defer cancelWorkers()
	pool := worker.NewPool(
		cfg.Worker.Count,
		cfg.Worker.QueueSize,
		cfg.Worker.TaskDelay,
		logger,
	)
	pool.Start(workerCtx)
	repository := postgres.NewDBOrderRepository(db)
	orderService := service.NewOrderServiceWithQueue(repository, pool)
	router := handler.NewRouter(orderService, logger)

	address := cfg.HTTPAddr
	logger.Info("starting HTTP server", slog.String("address", address))

	server := &http.Server{
		Addr:    address,
		Handler: router,
	}

	signalCtx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stop()

	serverErr := make(chan error, 1)
	go func() {
		serverErr <- server.ListenAndServe()
	}()

	select {
	case <-signalCtx.Done():
		logger.Info("shutdown signal received")
	case err := <-serverErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("HTTP server stopped", "error", err.Error())
		}
	}
	shutdownTimeout := cfg.ShutdownTimeout
	logger.Info("graceful shutdown started", "timeout", shutdownTimeout)

	shutdownCtx, cancelShutdown := context.WithTimeout(
		context.Background(),
		shutdownTimeout,
	)
	defer cancelShutdown()

	shutdownHTTPAndWorkers(shutdownCtx, server, cancelWorkers, pool, logger)

	if err := db.Close(); err != nil {
		logger.Error("database close failed", "error", err.Error())
		return
	}

	logger.Info("database connection closed")

	if shutdownCtx.Err() == nil {
		logger.Info("graceful shutdown completed")
	}
}

func shutdownHTTPAndWorkers(shutdownCtx context.Context, server *http.Server, cancelWorkers context.CancelFunc, pool *worker.Pool, logger *slog.Logger) {
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("HTTP shutdown failed", "error", err.Error())
		_ = server.Close()
	}
	cancelWorkers()

	done := make(chan struct{})

	go func() {
		pool.Wait()
		close(done)
	}()

	select {
	case <-done:
		logger.Info("all workers stopped")

	case <-shutdownCtx.Done():
		logger.Warn("worker shutdown timeout")
	}
}
