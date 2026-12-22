package worker_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"order_service/internal/worker"
)

type event struct {
	Message string `json:"msg"`
	Worker  int    `json:"worker_id"`
	Order   int64  `json:"order_id"`
}

type eventLog struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *eventLog) Write(data []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(data)
}

func events(t *testing.T, log *eventLog, message string) []event {
	t.Helper()
	log.mu.Lock()
	defer log.mu.Unlock()
	var result []event
	for line := range bytes.Lines(log.buf.Bytes()) {
		var e event
		require.NoError(t, json.Unmarshal(line, &e))
		if e.Message == message {
			result = append(result, e)
		}
	}
	return result
}

func TestPoolConcurrencyLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var log eventLog
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		pool := worker.NewPool(2, 5, time.Second, slog.New(slog.NewJSONHandler(&log, nil)))
		pool.Start(ctx)
		for id := int64(1); id <= 5; id++ {
			go pool.Submit(id)
		}
		
		for tick, want := range []struct{ started, sent int }{{2, 0}, {4, 2}, {5, 4}, {5, 5}} {
			if tick > 0 {
				time.Sleep(time.Second)
			}
			synctest.Wait()
			require.Len(t, events(t, &log, "processing order"), want.started)
			require.Len(t, events(t, &log, "receipt sent"), want.sent)
		}
		var ids []int64
		for _, e := range events(t, &log, "receipt sent") {
			require.Contains(t, []int{1, 2}, e.Worker)
			ids = append(ids, e.Order)
		}
		require.ElementsMatch(t, []int64{1, 2, 3, 4, 5}, ids)
		cancel()
		pool.Wait()
	})
}

func TestPoolCancelBusyAndIdleWorkers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var log eventLog
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		pool := worker.NewPool(3, 1, time.Hour, slog.New(slog.NewJSONHandler(&log, nil)))
		pool.Start(ctx)
		pool.Submit(42)
		synctest.Wait()
		started := events(t, &log, "processing order")
		require.Len(t, started, 1)
		require.Equal(t, int64(42), started[0].Order)
		done := make(chan struct{})
		go func() {
			pool.Wait()
			close(done)
		}()
		synctest.Wait()
		select {
		case <-done:
			t.Fatal("Wait returned before cancellation")
		default:
		}
		cancel()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("workers did not stop on cancellation")
		}
		synctest.Wait()
		require.Equal(t, []event{{"receipt processing cancelled", started[0].Worker, 42}}, events(t, &log, "receipt processing cancelled"))
		require.Empty(t, events(t, &log, "receipt sent"))
		var stopped []int
		for _, e := range events(t, &log, "worker stopped") {
			stopped = append(stopped, e.Worker)
		}
		require.ElementsMatch(t, []int{1, 2, 3}, stopped)
	})
}

func TestPoolFullQueueDropsOnlyOverflow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var log eventLog
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		pool := worker.NewPool(1, 1, time.Second, slog.New(slog.NewJSONHandler(&log, nil)))
		pool.Start(ctx)
		pool.Submit(1)
		synctest.Wait()
		pool.Submit(2)
		pool.Submit(3)
		synctest.Wait()
		require.Equal(t, []event{{"worker queue is full", 0, 3}}, events(t, &log, "worker queue is full"))
		time.Sleep(3 * time.Second)
		synctest.Wait()
		cancel()
		pool.Wait()
		require.Equal(t, []event{{"receipt sent", 1, 1}, {"receipt sent", 1, 2}}, events(t, &log, "receipt sent"))
	})
}
