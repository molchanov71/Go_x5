package worker

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

type Task struct {
	OrderID int64
}

type Pool struct {
	tasks       chan Task
	workerCount int
	taskDelay   time.Duration
	wg          sync.WaitGroup
	logger      *slog.Logger
}

func NewPool(
	workerCount int,
	queueSize int,
	taskDelay time.Duration,
	logger *slog.Logger,
) *Pool {
	return &Pool{
		tasks:       make(chan Task, queueSize),
		workerCount: workerCount,
		taskDelay:   taskDelay,
		logger:      logger,
	}
}

func (p *Pool) Start(ctx context.Context) {
	for i := 1; i <= p.workerCount; i++ {
		p.wg.Add(1)
		go p.worker(ctx, i)
	}
}

func (p *Pool) worker(ctx context.Context, workerID int) {
	defer p.wg.Done()

	p.logger.Info("worker started", "worker_id", workerID)

	defer p.logger.Info("worker stopped", "worker_id", workerID)

	for {
		select {
		case <-ctx.Done():
			return
		case task := <-p.tasks:
			if ctx.Err() != nil {
				return
			}
			p.processTask(ctx, workerID, task)
		}
	}
}

func (p *Pool) processTask(ctx context.Context, workerID int, task Task) {
	p.logger.Info("processing order", "worker_id", workerID, "order_id", task.OrderID)

	timer := time.NewTimer(p.taskDelay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		p.logger.Warn("receipt processing cancelled", "worker_id", workerID, "order_id", task.OrderID)
		return
	case <-timer.C:
		p.logger.Info("receipt sent", "worker_id", workerID, "order_id", task.OrderID)
	}
}

func (p *Pool) Submit(orderID int64) {
	task := Task{
		OrderID: orderID,
	}
	select {
	case p.tasks <- task:
		p.logger.Info("order added to queue", "order_id", orderID)
	default:
		p.logger.Warn("worker queue is full", "order_id", orderID)
	}
}

func (p *Pool) Wait() {
	p.wg.Wait()
}
