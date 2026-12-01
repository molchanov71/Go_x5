package pool

import (
	"context"
	"errors"
	"sync"
)

var (
	ErrWorkers = errors.New("workers must be positive")
	ErrQueue   = errors.New("queue size must not be negative")
	ErrHandler = errors.New("handler must not be nil")
)

type Order struct{ ID int }
type Result struct {
	OrderID      int
	Confirmation string
	Err          error
}
type Handler func(context.Context, Order) (string, error)

// Run возвращает результаты в порядке завершения. Ошибка отдельного заказа
// остаётся в Result.Err; отмена всей обработки возвращается вторым значением.
// handle обязан сам реагировать на ctx: пул не может прервать чужую функцию.
func Run(ctx context.Context, workers, queueSize int, orders []Order, handle Handler) ([]Result, error) {
	if workers <= 0 {
		return nil, ErrWorkers
	}
	if queueSize < 0 {
		return nil, ErrQueue
	}
	if handle == nil {
		return nil, ErrHandler
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	var wg sync.WaitGroup
	jobs := make(chan Order, queueSize)
	results := make(chan Result)
	for range workers {
		wg.Add(1)
		go func (){
			defer wg.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case order, ok := <-jobs:
					if !ok {
						return
					}
					if ctx.Err() != nil {
						return
					}
					cnf, err := handle(ctx, order)
					res := Result{OrderID: order.ID, Confirmation: cnf, Err: err}
					select {
					case <-ctx.Done():
						return
					case results <- res:
					}
				}
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer close(jobs)
		for _, order := range orders {
			select {
			case <-ctx.Done():
				return
			case jobs <- order:
			}
		}
	}()

	go func(){
		wg.Wait()
		close(results)
	}()

	var out []Result
	for result := range results {
		out = append(out, result)
	}
	return out, ctx.Err()
}
