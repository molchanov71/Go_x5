package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"

	"order_service/internal/order"
)

type DBOrderRepository struct {
	db *sqlx.DB
}

var _ order.Repository = (*DBOrderRepository)(nil)

func NewDBOrderRepository(db *sqlx.DB) *DBOrderRepository {
	return &DBOrderRepository{db: db}
}

func (r *DBOrderRepository) Create(ctx context.Context, value order.Order) (order.Order, error) {
	timeoutContext, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	tx, err := r.db.BeginTxx(timeoutContext, nil)
	if err != nil {
		return order.Order{}, err
	}
	defer tx.Rollback()

	var saved order.Order
	err = tx.GetContext(timeoutContext, &saved, `
		INSERT INTO orders (total_price, status, created_at)
		VALUES ($1, $2, $3)
		RETURNING id, total_price, status, created_at
	`, value.TotalPrice, value.Status, value.CreatedAt)
	if err != nil {
		return order.Order{}, fmt.Errorf("create order: %w", err)
	}

	saved.Items = make([]order.Item, 0, len(value.Items))
	for _, item := range value.Items {
		var savedItem order.Item
		err := tx.GetContext(timeoutContext, &savedItem, `
			INSERT INTO items (name, quantity, price)
			VALUES ($1, $2, $3)
			RETURNING id, name, quantity, price
		`, item.Name, item.Quantity, item.Price)
		if err != nil {
			return order.Order{}, fmt.Errorf("create item %q: %w", item.Name, err)
		}
		_, err = tx.ExecContext(timeoutContext, `
			INSERT INTO order_items (order_id, item_id) VALUES ($1, $2)
		`, saved.ID, savedItem.ID)
		if err != nil {
			return order.Order{}, fmt.Errorf("link item %d: %w", savedItem.ID, err)
		}
		saved.Items = append(saved.Items, savedItem)
	}

	saved.History = make([]order.StatusChange, 0, len(value.History))
	for _, change := range value.History {
		savedChange, err := insertStatusChange(timeoutContext, tx, saved.ID, change)
		if err != nil {
			return order.Order{}, err
		}
		saved.History = append(saved.History, savedChange)
	}
	if err := tx.Commit(); err != nil {
		if ctxErr := timeoutContext.Err(); ctxErr != nil {
			return order.Order{}, ctxErr
		}
		return order.Order{}, fmt.Errorf("commit order creation: %w", err)
	}
	return saved, nil
}

func (r *DBOrderRepository) GetByID(ctx context.Context, id int64) (order.Order, error) {
	timeoutContext, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	tx, err := r.db.BeginTxx(timeoutContext, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return order.Order{}, err
	}
	defer tx.Rollback()

	var value order.Order
	err = tx.GetContext(timeoutContext, &value, `
		SELECT id, total_price, status, created_at FROM orders WHERE id = $1
	`, id)
	if errors.Is(err, sql.ErrNoRows) {
		return order.Order{}, fmt.Errorf("%w: id %d", order.ErrOrderNotFound, id)
	}
	if err != nil {
		return order.Order{}, fmt.Errorf("get order %d: %w", id, err)
	}

	value.Items = make([]order.Item, 0)
	err = tx.SelectContext(timeoutContext, &value.Items, `
		SELECT i.id, i.name, i.quantity, i.price
		FROM order_items AS oi
		JOIN items AS i ON i.id = oi.item_id
		WHERE oi.order_id = $1
		ORDER BY i.id
	`, id)
	if err != nil {
		return order.Order{}, fmt.Errorf("get items for order %d: %w", id, err)
	}
	value.History, err = selectHistory(timeoutContext, tx, id)
	if err != nil {
		return order.Order{}, err
	}
	if err := tx.Commit(); err != nil {
		if ctxErr := timeoutContext.Err(); ctxErr != nil {
			return order.Order{}, ctxErr
		}
		return order.Order{}, fmt.Errorf("commit order read: %w", err)
	}
	return value, nil
}

func (r *DBOrderRepository) List(ctx context.Context) ([]order.Order, error) {
	timeoutContext, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var ids []int64
	if err := r.db.SelectContext(timeoutContext, &ids, `SELECT id FROM orders ORDER BY id`); err != nil {
		return nil, fmt.Errorf("list order ids: %w", err)
	}
	values := make([]order.Order, 0, len(ids))
	for _, id := range ids {
		value, err := r.GetByID(timeoutContext, id)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, nil
}

func (r *DBOrderRepository) Update(ctx context.Context, value order.Order) (order.Order, error) {
	timeoutContext, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	tx, err := r.db.BeginTxx(timeoutContext, nil)
	if err != nil {
		return order.Order{}, err
	}
	defer tx.Rollback()

	var currentStatus order.Status
	err = tx.GetContext(timeoutContext, &currentStatus, `
		SELECT status FROM orders WHERE id = $1 FOR UPDATE
	`, value.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return order.Order{}, fmt.Errorf("%w: id %d", order.ErrOrderNotFound, value.ID)
	}
	if err != nil {
		return order.Order{}, fmt.Errorf("lock order %d: %w", value.ID, err)
	}
	storedHistory, err := selectHistory(timeoutContext, tx, value.ID)
	if err != nil {
		return order.Order{}, err
	}
	if len(value.History) != len(storedHistory)+1 {
		return order.Order{}, fmt.Errorf("%w: stale history for order %d", order.ErrInvalidStatusTransition, value.ID)
	}
	for i, stored := range storedHistory {
		incoming := value.History[i]
		if incoming.ID != stored.ID || incoming.Status != stored.Status || !incoming.ChangedAt.Equal(stored.ChangedAt) {
			return order.Order{}, fmt.Errorf("%w: stale history for order %d", order.ErrInvalidStatusTransition, value.ID)
		}
	}
	change := value.History[len(storedHistory)]
	if change.Status != value.Status || currentStatus == value.Status {
		return order.Order{}, fmt.Errorf("%w: inconsistent status history", order.ErrInvalidStatusTransition)
	}
	_, err = tx.ExecContext(timeoutContext, `UPDATE orders SET status = $1 WHERE id = $2`, value.Status, value.ID)
	if err != nil {
		return order.Order{}, fmt.Errorf("update order status: %w", err)
	}
	savedChange, err := insertStatusChange(timeoutContext, tx, value.ID, change)
	if err != nil {
		return order.Order{}, err
	}
	if err := tx.Commit(); err != nil {
		if ctxErr := timeoutContext.Err(); ctxErr != nil {
			return order.Order{}, ctxErr
		}
		return order.Order{}, fmt.Errorf("commit status update: %w", err)
	}
	
	value.History = append(storedHistory, savedChange)
	return value, nil
}

func selectHistory(ctx context.Context, db sqlx.QueryerContext, id int64) ([]order.StatusChange, error) {
	history := make([]order.StatusChange, 0)
	err := sqlx.SelectContext(ctx, db, &history, `
		SELECT sc.id, sc.status, sc.changed_at
		FROM order_status_changes AS osc
		JOIN status_changes AS sc ON sc.id = osc.status_change_id
		WHERE osc.order_id = $1
		ORDER BY sc.changed_at, sc.id
	`, id)
	if err != nil {
		return nil, fmt.Errorf("get history for order %d: %w", id, err)
	}
	return history, nil
}

func insertStatusChange(ctx context.Context, tx *sqlx.Tx, id int64, change order.StatusChange) (order.StatusChange, error) {
	var saved order.StatusChange
	err := tx.GetContext(ctx, &saved, `
		INSERT INTO status_changes (status, changed_at)
		VALUES ($1, $2)
		RETURNING id, status, changed_at
	`, change.Status, change.ChangedAt)
	if err != nil {
		return order.StatusChange{}, fmt.Errorf("create status change: %w", err)
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO order_status_changes (order_id, status_change_id) VALUES ($1, $2)
	`, id, saved.ID)
	if err != nil {
		return order.StatusChange{}, fmt.Errorf("link status change: %w", err)
	}
	return saved, nil
}
