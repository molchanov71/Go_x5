package main

import (
	"errors"
	"log/slog"
	"net/http"
	"os"

	_ "order_service/docs"
	"order_service/internal/handler"
	"order_service/internal/repository/memory"
	"order_service/internal/service"
)

// @title Orders API
// @version 1.0
// @description Backend-сервис заказов на Go
// @BasePath /
func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	repository := memory.NewOrderRepository()
	orderService := service.NewOrderService(repository)
	router := handler.NewRouter(orderService, logger)

	address := envOrDefault("HTTP_ADDR", ":8080")
	logger.Info("starting HTTP server", slog.String("address", address))

	server := &http.Server{
		Addr:    address,
		Handler: router,
	}

	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Error("HTTP server stopped", slog.String("error", err.Error()))
		os.Exit(1)
	}
}

func envOrDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
