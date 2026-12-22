package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/require"

	"order_service/internal/order"
	"order_service/internal/repository/postgres"
	"order_service/internal/service"
)

func newRepository(t *testing.T) (*postgres.DBOrderRepository, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, mock.ExpectationsWereMet())
		db.Close()
	})
	return postgres.NewDBOrderRepository(sqlx.NewDb(db, "sqlmock")), mock
}

type taskQueue []int64

func (q *taskQueue) Submit(id int64) { *q = append(*q, id) }

func expectOrderInserts(mock sqlmock.Sqlmock) {
	now := time.Now().UTC()
	mock.ExpectBegin()
	mock.ExpectQuery("INSERT INTO orders").
		WithArgs(int64(250), order.StatusNew, sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id", "total_price", "status", "created_at"}).
			AddRow(1, 250, "new", now))
	mock.ExpectQuery("INSERT INTO items").WithArgs("tea", 2, int64(125)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "quantity", "price"}).
			AddRow(10, "tea", 2, 125))
	mock.ExpectExec("INSERT INTO order_items").WithArgs(int64(1), int64(10)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("INSERT INTO status_changes").WithArgs(order.StatusNew, sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id", "status", "changed_at"}).AddRow(20, "new", now))
	mock.ExpectExec("INSERT INTO order_status_changes").WithArgs(int64(1), int64(20)).
		WillReturnResult(sqlmock.NewResult(0, 1))
}

func TestCreateCommitFailureDoesNotQueue(t *testing.T) {
	repository, mock := newRepository(t)
	expectOrderInserts(mock)
	wantErr := errors.New("commit failed")
	mock.ExpectCommit().WillReturnError(wantErr)
	var queue taskQueue
	_, err := service.NewOrderServiceWithQueue(repository, &queue).Create(t.Context(), order.CreateOrderInput{
		Items: []order.Item{{Name: "tea", Quantity: 2, Price: 125}},
	})
	require.ErrorIs(t, err, wantErr)
	require.Empty(t, queue)
}

func TestOrderServiceCreateWithDBRepository(t *testing.T) {
	repository, mock := newRepository(t)
	expectOrderInserts(mock)
	mock.ExpectCommit()

	var queue taskQueue
	value, err := service.NewOrderServiceWithQueue(repository, &queue).Create(context.Background(), order.CreateOrderInput{
		Items: []order.Item{{Name: "tea", Quantity: 2, Price: 125}},
	})
	require.NoError(t, err)
	require.Equal(t, taskQueue{1}, queue)
	require.Equal(t, int64(250), value.TotalPrice)
	require.Equal(t, order.StatusNew, value.Status)
	require.Len(t, value.Items, 1)
	require.Equal(t, int64(10), value.Items[0].ID)
	require.Len(t, value.History, 1)
	require.Equal(t, int64(20), value.History[0].ID)
}

func TestCreateRollsBackWhenHistoryLinkFails(t *testing.T) {
	repository, mock := newRepository(t)
	now := time.Now().UTC()
	wantErr := errors.New("history link failed")
	mock.ExpectBegin()
	mock.ExpectQuery("INSERT INTO orders").
		WillReturnRows(sqlmock.NewRows([]string{"id", "total_price", "status", "created_at"}).
			AddRow(1, 100, "new", now))
	mock.ExpectQuery("INSERT INTO items").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "quantity", "price"}).AddRow(10, "tea", 1, 100))
	mock.ExpectExec("INSERT INTO order_items").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("INSERT INTO status_changes").
		WillReturnRows(sqlmock.NewRows([]string{"id", "status", "changed_at"}).AddRow(20, "new", now))
	mock.ExpectExec("INSERT INTO order_status_changes").WillReturnError(wantErr)
	mock.ExpectRollback()

	var queue taskQueue
	value, err := service.NewOrderServiceWithQueue(repository, &queue).Create(context.Background(), order.CreateOrderInput{
		Items: []order.Item{{Name: "tea", Quantity: 1, Price: 100}},
	})
	require.ErrorIs(t, err, wantErr)
	require.Empty(t, value)
	require.Empty(t, queue)
}

func TestGetByIDMissingOrder(t *testing.T) {
	repository, mock := newRepository(t)
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT id, total_price, status, created_at FROM orders").WithArgs(int64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "total_price", "status", "created_at"}))
	mock.ExpectRollback()
	_, err := repository.GetByID(context.Background(), 42)
	require.ErrorIs(t, err, order.ErrOrderNotFound)
}

func TestOrderServiceHistoryWithDBRepository(t *testing.T) {
	repository, mock := newRepository(t)
	now := time.Now().UTC()
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT id, total_price, status, created_at FROM orders").WithArgs(int64(1)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "total_price", "status", "created_at"}).AddRow(1, 100, "new", now))
	mock.ExpectQuery("SELECT i.id, i.name, i.quantity, i.price").WithArgs(int64(1)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "quantity", "price"}).AddRow(10, "tea", 1, 100))
	mock.ExpectQuery("SELECT sc.id, sc.status, sc.changed_at").WithArgs(int64(1)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "status", "changed_at"}).AddRow(20, "new", now))
	mock.ExpectCommit()

	history, err := service.NewOrderService(repository).History(context.Background(), 1)
	require.NoError(t, err)
	require.Equal(t, []order.StatusChange{{ID: 20, Status: order.StatusNew, ChangedAt: now}}, history)
}

func expectStatusUpdate(mock sqlmock.Sqlmock) order.Order {
	now := time.Now().UTC()
	value := order.Order{ID: 1, Status: order.StatusProcessing, History: []order.StatusChange{
		{ID: 10, Status: order.StatusNew, ChangedAt: now},
		{Status: order.StatusProcessing, ChangedAt: now.Add(time.Second)},
	}}
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT status FROM orders .* FOR UPDATE").WithArgs(int64(1)).
		WillReturnRows(sqlmock.NewRows([]string{"status"}).AddRow("new"))
	mock.ExpectQuery("SELECT sc.id, sc.status, sc.changed_at").WithArgs(int64(1)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "status", "changed_at"}).AddRow(10, "new", now))
	mock.ExpectExec("UPDATE orders SET status").WithArgs(order.StatusProcessing, int64(1)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("INSERT INTO status_changes").WithArgs(order.StatusProcessing, now.Add(time.Second)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "status", "changed_at"}).AddRow(11, "processing", now.Add(time.Second)))
	return value
}

func TestUpdateRollsBackWhenHistoryLinkFails(t *testing.T) {
	repository, mock := newRepository(t)
	value := expectStatusUpdate(mock)
	wantErr := errors.New("history link failed")
	mock.ExpectExec("INSERT INTO order_status_changes").WithArgs(int64(1), int64(11)).WillReturnError(wantErr)
	mock.ExpectRollback()
	saved, err := repository.Update(t.Context(), value)
	require.ErrorIs(t, err, wantErr)
	require.Empty(t, saved)
}

func TestUpdateAppendsOnlyNewHistory(t *testing.T) {
	repository, mock := newRepository(t)
	value := expectStatusUpdate(mock)
	mock.ExpectExec("INSERT INTO order_status_changes").WithArgs(int64(1), int64(11)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	saved, err := repository.Update(context.Background(), value)
	require.NoError(t, err)
	require.Len(t, saved.History, 2)
	require.Equal(t, int64(10), saved.History[0].ID)
	require.Equal(t, int64(11), saved.History[1].ID)
	require.Zero(t, value.History[1].ID)
}

func TestUpdateRejectsConcurrentHistoryChange(t *testing.T) {
	repository, mock := newRepository(t)
	now := time.Now().UTC()
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT status FROM orders .* FOR UPDATE").
		WillReturnRows(sqlmock.NewRows([]string{"status"}).AddRow("processing"))
	mock.ExpectQuery("SELECT sc.id, sc.status, sc.changed_at").
		WillReturnRows(sqlmock.NewRows([]string{"id", "status", "changed_at"}).
			AddRow(10, "new", now).AddRow(11, "processing", now.Add(time.Second)))
	mock.ExpectRollback()

	_, err := repository.Update(context.Background(), order.Order{
		ID: 1, Status: order.StatusCancelled,
		History: []order.StatusChange{
			{ID: 10, Status: order.StatusNew, ChangedAt: now},
			{Status: order.StatusCancelled, ChangedAt: now.Add(2 * time.Second)},
		},
	})
	require.ErrorIs(t, err, order.ErrInvalidStatusTransition)
}
