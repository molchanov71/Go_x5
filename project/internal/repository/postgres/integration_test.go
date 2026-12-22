package postgres_test

import (
	"crypto/rand"
	"io/fs"
	"net/url"
	"os"
	"strings"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/jmoiron/sqlx"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"

	"order_service"
	"order_service/internal/order"
	"order_service/internal/repository/postgres"
	"order_service/internal/service"
)

func TestPostgresOrderAfterReconnect(t *testing.T) {
	raw := os.Getenv("TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("set TEST_DATABASE_URL to run with a dedicated PostgreSQL test database")
	}
	dsn, err := url.Parse(raw)
	require.NoError(t, err)
	require.True(t, strings.HasSuffix(dsn.Path, "_test"), "test database name must end in _test")
	ctx := t.Context()
	admin, err := sqlx.ConnectContext(ctx, "pgx", raw)
	require.NoError(t, err)
	defer admin.Close()
	schema := "orders_" + strings.ToLower(rand.Text())
	_, err = admin.ExecContext(ctx, "CREATE SCHEMA "+schema)
	require.NoError(t, err)
	defer func() {
		_, err := admin.ExecContext(ctx, "DROP SCHEMA "+schema+" CASCADE")
		require.NoError(t, err)
	}()
	query := dsn.Query()
	query.Set("search_path", schema)
	dsn.RawQuery = query.Encode()
	connect := func() *sqlx.DB {
		t.Helper()
		db, err := sqlx.ConnectContext(ctx, "pgx", dsn.String())
		require.NoError(t, err)
		return db
	}
	db := connect()
	defer db.Close()
	migrations, err := fs.Sub(order_service.MigrationsFS, "migrations")
	require.NoError(t, err)
	provider, err := goose.NewProvider(goose.DialectPostgres, db.DB, migrations)
	require.NoError(t, err)
	_, err = provider.Up(ctx)
	require.NoError(t, err)

	var queue taskQueue
	svc := service.NewOrderServiceWithQueue(postgres.NewDBOrderRepository(db), &queue)
	input := order.CreateOrderInput{Items: []order.Item{{Name: "tea", Quantity: 2, Price: 125}, {Name: "milk", Quantity: 1, Price: 50}}}
	saved, err := svc.Create(ctx, input)
	require.NoError(t, err)
	require.Equal(t, taskQueue{saved.ID}, queue)
	require.NoError(t, db.Close())

	reopened := connect()
	defer reopened.Close()
	repo := postgres.NewDBOrderRepository(reopened)
	found, err := repo.GetByID(ctx, saved.ID)
	require.NoError(t, err)
	require.Equal(t, int64(300), found.TotalPrice)
	require.Equal(t, saved.Items, found.Items)
	require.Len(t, found.Items, 2)
	require.Len(t, found.History, 1)
	require.Equal(t, order.StatusNew, found.History[0].Status)
	require.True(t, saved.History[0].ChangedAt.Equal(found.History[0].ChangedAt))

	// Fail the last insert and verify that no partial order remains.
	_, err = reopened.ExecContext(ctx, "ALTER TABLE order_status_changes ADD CHECK (false) NOT VALID")
	require.NoError(t, err)
	_, err = service.NewOrderServiceWithQueue(repo, &queue).Create(ctx, input)
	require.ErrorContains(t, err, "order_status_changes")
	require.Equal(t, taskQueue{saved.ID}, queue)
	for table, want := range map[string]int{"orders": 1, "items": 2, "order_items": 2, "status_changes": 1, "order_status_changes": 1} {
		var count int
		require.NoError(t, reopened.GetContext(ctx, &count, "SELECT count(*) FROM "+table))
		require.Equal(t, want, count, table)
	}
}
