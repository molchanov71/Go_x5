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

func testDatabaseURL(t *testing.T) string {
	t.Helper()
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
	t.Cleanup(func() { admin.Close() })
	schema := "orders_" + strings.ToLower(rand.Text())
	_, err = admin.ExecContext(ctx, "CREATE SCHEMA "+schema)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := admin.Exec("DROP SCHEMA " + schema + " CASCADE")
		require.NoError(t, err)
	})
	query := dsn.Query()
	query.Set("search_path", schema)
	dsn.RawQuery = query.Encode()
	return dsn.String()
}

func migratedDatabase(t *testing.T, dsn string) (*sqlx.DB, *goose.Provider) {
	t.Helper()
	ctx := t.Context()
	db, err := sqlx.ConnectContext(ctx, "pgx", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	migrations, err := fs.Sub(order_service.MigrationsFS, "migrations")
	require.NoError(t, err)
	provider, err := goose.NewProvider(goose.DialectPostgres, db.DB, migrations)
	require.NoError(t, err)
	_, err = provider.Up(ctx)
	require.NoError(t, err)

	return db, provider
}

func TestPostgresOrderAfterReconnect(t *testing.T) {
	ctx := t.Context()
	dsn := testDatabaseURL(t)
	db, _ := migratedDatabase(t, dsn)
	var queue taskQueue
	svc := service.NewOrderServiceWithQueue(postgres.NewDBOrderRepository(db), &queue)
	input := order.CreateOrderInput{Items: []order.Item{{Name: "tea", Quantity: 2, Price: 125}, {Name: "milk", Quantity: 1, Price: 50}}}
	saved, err := svc.Create(ctx, input)
	require.NoError(t, err)
	require.Equal(t, taskQueue{saved.ID}, queue)
	updated, err := svc.UpdateStatus(ctx, saved.ID, order.StatusProcessing)
	require.NoError(t, err)
	require.Equal(t, taskQueue{saved.ID}, queue)
	require.NoError(t, db.Close())

	reopened, err := sqlx.ConnectContext(ctx, "pgx", dsn)
	require.NoError(t, err)
	defer reopened.Close()
	repo := postgres.NewDBOrderRepository(reopened)
	found, err := repo.GetByID(ctx, saved.ID)
	require.NoError(t, err)
	require.Equal(t, int64(300), found.TotalPrice)
	require.Equal(t, saved.Items, found.Items)
	require.Len(t, found.Items, 2)
	require.Equal(t, order.StatusProcessing, found.Status)
	require.Len(t, found.History, 2)
	require.Equal(t, order.StatusProcessing, found.History[1].Status)
	require.Equal(t, updated.History, found.History)
	require.Equal(t, order.StatusNew, found.History[0].Status)
	require.True(t, saved.History[0].ChangedAt.Equal(found.History[0].ChangedAt))

}

func TestPostgresRollbackOnHistoryFailure(t *testing.T) {
	ctx := t.Context()
	db, _ := migratedDatabase(t, testDatabaseURL(t))
	var queue taskQueue
	svc := service.NewOrderServiceWithQueue(postgres.NewDBOrderRepository(db), &queue)
	input := order.CreateOrderInput{Items: []order.Item{{Name: "tea", Quantity: 2, Price: 125}}}
	saved, err := svc.Create(ctx, input)
	require.NoError(t, err)
	// NOT VALID preserves the existing link but rejects subsequent inserts.
	_, err = db.ExecContext(ctx, "ALTER TABLE order_status_changes ADD CONSTRAINT reject_history_link CHECK (false) NOT VALID")
	require.NoError(t, err)
	_, err = svc.UpdateStatus(ctx, saved.ID, order.StatusProcessing)
	require.ErrorContains(t, err, "reject_history_link")
	after, err := svc.GetByID(ctx, saved.ID)
	require.NoError(t, err)
	require.Equal(t, order.StatusNew, after.Status)
	require.Equal(t, saved.History, after.History)

	_, err = svc.Create(ctx, input)
	require.ErrorContains(t, err, "reject_history_link")
	require.Equal(t, taskQueue{saved.ID}, queue)
	for _, table := range []string{"orders", "items", "order_items", "status_changes", "order_status_changes"} {
		var count int
		require.NoError(t, db.GetContext(ctx, &count, "SELECT count(*) FROM "+table))
		require.Equal(t, 1, count, table)
	}
}

func TestPostgresMigrationRoundTrip(t *testing.T) {
	ctx := t.Context()
	db, provider := migratedDatabase(t, testDatabaseURL(t))
	tables := func() []string {
		t.Helper()
		var names []string
		require.NoError(t, db.SelectContext(ctx, &names, `SELECT tablename FROM pg_tables
 WHERE schemaname = current_schema() AND tablename <> 'goose_db_version'`))
		return names
	}
	want := []string{"orders", "items", "order_items", "status_changes", "order_status_changes"}
	require.ElementsMatch(t, want, tables())
	_, err := provider.DownTo(ctx, 0)
	require.NoError(t, err)
	require.Empty(t, tables())
	_, err = provider.Up(ctx)
	require.NoError(t, err)
	require.ElementsMatch(t, want, tables())
	svc := service.NewOrderService(postgres.NewDBOrderRepository(db))
	saved, err := svc.Create(ctx, order.CreateOrderInput{Items: []order.Item{{Name: "Keyboard", Quantity: 2, Price: 500}}})
	require.NoError(t, err)
	found, err := svc.GetByID(ctx, saved.ID)
	require.NoError(t, err)
	require.Equal(t, int64(1000), found.TotalPrice)
	require.Equal(t, saved.Items, found.Items)
	require.Equal(t, saved.History, found.History)
}
