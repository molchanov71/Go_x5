package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"order_service/internal/worker"
)

func TestShutdownWaitsForActiveRequestBeforeStoppingWorkers(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	logger := slog.New(slog.DiscardHandler)
	workers, stop := context.WithCancel(t.Context())
	defer stop()
	pool := worker.NewPool(1, 1, time.Hour, logger)
	pool.Start(workers)

	entered := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		select {
		case <-release:
			pool.Submit(42)
			w.WriteHeader(http.StatusCreated)
		case <-ctx.Done():
			w.WriteHeader(http.StatusGatewayTimeout)
		}
	}))
	defer server.Close()
	started := make(chan struct{})
	server.Config.RegisterOnShutdown(func() { close(started) })

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL, nil)
	require.NoError(t, err)
	result := make(chan int, 1)
	go func() {
		resp, err := server.Client().Do(req)
		if err != nil {
			result <- 0
			return
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
		result <- resp.StatusCode
	}()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("request did not start")
	}
	done := make(chan struct{})
	go func() {
		shutdownHTTPAndWorkers(ctx, server.Config, stop, pool, logger)
		close(done)
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("shutdown did not start")
	}
	require.NoError(t, workers.Err(), "workers stopped during active request")
	close(release)
	require.Equal(t, http.StatusCreated, <-result)
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("shutdown timed out")
	}
	require.ErrorIs(t, workers.Err(), context.Canceled)
	require.NoError(t, ctx.Err())
}
