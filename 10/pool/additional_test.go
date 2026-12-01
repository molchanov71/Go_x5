package pool

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"
)

func runPoolWithDeadline(t *testing.T, workers, queueSize int, input []Order, handle Handler) []Result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	type outcome struct {
		results []Result
		err     error
	}
	done := make(chan outcome, 1)
	go func() {
		out, err := Run(ctx, workers, queueSize, input, handle)
		done <- outcome{results: out, err: err}
	}()
	select {
	case got := <-done:
		if got.err != nil {
			t.Fatalf("pool failed: %v", got.err)
		}
		return got.results
	case <-time.After(3 * time.Second):
		t.Fatal("pool did not return before deadline")
		return nil
	}
}

func TestSingleWorkerUnbufferedQueue(t *testing.T) {
	input := orders(10)
	var calls atomic.Int32
	out := runPoolWithDeadline(t, 1, 0, input, func(ctx context.Context, o Order) (string, error) {
		calls.Add(1)
		return fmt.Sprintf("confirmed-%d", o.ID), nil
	})
	if len(out) != len(input) || calls.Load() != int32(len(input)) {
		t.Fatalf("results=%d calls=%d want=%d", len(out), calls.Load(), len(input))
	}
	// Один работник сохраняет порядок входных элементов.
	for i, result := range out {
		if result.OrderID != input[i].ID || result.Err != nil ||
			result.Confirmation != fmt.Sprintf("confirmed-%d", input[i].ID) {
			t.Fatalf("result[%d]=%+v", i, result)
		}
	}
}

func TestRepeatedOrderIDs(t *testing.T) {
	input := []Order{{ID: 7}, {ID: 2}, {ID: 7}, {ID: 7}, {ID: 2}}
	var calls atomic.Int32
	out := runPoolWithDeadline(t, 3, 2, input, func(ctx context.Context, o Order) (string, error) {
		return fmt.Sprintf("call-%d", calls.Add(1)), nil
	})
	if len(out) != len(input) || calls.Load() != int32(len(input)) {
		t.Fatalf("results=%d calls=%d want=%d", len(out), calls.Load(), len(input))
	}
	counts := make(map[int]int)
	confirmations := make(map[string]bool)
	for _, result := range out {
		if result.Err != nil || result.Confirmation == "" || confirmations[result.Confirmation] {
			t.Fatalf("unexpected or reused result: %+v", result)
		}
		confirmations[result.Confirmation] = true
		counts[result.OrderID]++
	}
	if len(counts) != 2 || counts[7] != 3 || counts[2] != 2 {
		t.Fatalf("result counts=%v want=map[2:2 7:3]", counts)
	}
}

func TestCancelAfterProcessingStarts(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	entered := make(chan struct{}, 1)
	done := make(chan error, 1)
	var calls, active atomic.Int32
	go func() {
		// Без буфера поставщик ждёт, пока единственный работник занят.
		_, err := Run(ctx, 1, 0, orders(10), func(ctx context.Context, o Order) (string, error) {
			calls.Add(1)
			active.Add(1)
			defer active.Add(-1)
			select {
			case entered <- struct{}{}:
			case <-ctx.Done():
				return "", ctx.Err()
			}
			<-ctx.Done()
			return "", ctx.Err()
		})
		done <- err
	}()
	select {
	case <-entered:
	case err := <-done:
		t.Fatalf("pool returned before processing started: %v", err)
	case <-ctx.Done():
		t.Fatal("handler did not start before deadline")
	}
	select {
	case err := <-done:
		t.Fatalf("pool returned while handler was still waiting: %v", err)
	default:
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err=%v want=context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("pool did not return after cancellation")
	}
	if calls.Load() != 1 || active.Load() != 0 {
		t.Fatalf("calls=%d active=%d want calls=1 active=0", calls.Load(), active.Load())
	}
}
