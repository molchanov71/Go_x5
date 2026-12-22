package config_test

import (
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"order_service/internal/config"
)

func cleanEnvironment(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	for _, key := range []string{
		"HTTP_ADDR", "SHUTDOWN_TIMEOUT", "DATABASE_URL", "DB_CONNECT_TIMEOUT",
		"DB_MAX_OPEN_CONNS", "DB_MAX_IDLE_CONNS", "DB_CONN_MAX_LIFETIME", "DB_CONN_MAX_IDLE_TIME",
		"WORKER_COUNT", "WORKER_QUEUE_SIZE", "WORKER_TASK_DELAY",
	} {
		t.Setenv(key, "")
		require.NoError(t, os.Unsetenv(key))
	}
}

func TestLoadDefaults(t *testing.T) {
	cleanEnvironment(t)
	got, err := config.Load()
	require.NoError(t, err)
	require.Equal(t, config.Config{
		HTTPAddr: ":8080", ShutdownTimeout: 10 * time.Second,
		Database: config.DatabaseConfig{
			URL:            "postgres://postgres:postgres@127.0.0.1:55414/order-service?sslmode=disable",
			ConnectTimeout: 15 * time.Second, MaxOpenConns: 25, MaxIdleConns: 10,
			ConnMaxLifetime: 30 * time.Minute, ConnMaxIdleTime: 5 * time.Minute,
		},
		Worker: config.WorkerConfig{Count: 3, QueueSize: 5, TaskDelay: 10 * time.Second},
	}, got)
}

func TestLoadEnvironmentOverridesDotEnv(t *testing.T) {
	cleanEnvironment(t)
	require.NoError(t, os.WriteFile(".env", []byte("HTTP_ADDR=:9090\nWORKER_COUNT=2\n"), 0600))
	for key, value := range map[string]string{
		"SHUTDOWN_TIMEOUT": "20s", "DATABASE_URL": "postgres://localhost/orders_test",
		"DB_CONNECT_TIMEOUT": "4s", "DB_MAX_OPEN_CONNS": "12", "DB_MAX_IDLE_CONNS": "0",
		"DB_CONN_MAX_LIFETIME": "1h", "DB_CONN_MAX_IDLE_TIME": "0s",
		"WORKER_COUNT": "6", "WORKER_QUEUE_SIZE": "32", "WORKER_TASK_DELAY": "250ms",
	} {
		t.Setenv(key, value)
	}
	got, err := config.Load()
	require.NoError(t, err)
	require.Equal(t, config.Config{
		HTTPAddr: ":9090", ShutdownTimeout: 20 * time.Second,
		Database: config.DatabaseConfig{
			URL: "postgres://localhost/orders_test", ConnectTimeout: 4 * time.Second,
			MaxOpenConns: 12, MaxIdleConns: 0, ConnMaxLifetime: time.Hour, ConnMaxIdleTime: 0,
		},
		Worker: config.WorkerConfig{Count: 6, QueueSize: 32, TaskDelay: 250 * time.Millisecond},
	}, got)
}

func TestLoadInvalidSettings(t *testing.T) {
	cleanEnvironment(t)
	for _, tc := range []struct{ key, value string }{
		{"WORKER_COUNT", "-1"}, {"WORKER_COUNT", "0"}, {"WORKER_COUNT", "abc"},
		{"WORKER_QUEUE_SIZE", "0"}, {"WORKER_QUEUE_SIZE", "bad"},
		{"WORKER_TASK_DELAY", "-1s"}, {"WORKER_TASK_DELAY", "10"},
		{"SHUTDOWN_TIMEOUT", "0s"}, {"SHUTDOWN_TIMEOUT", "invalid"},
		{"DB_CONNECT_TIMEOUT", "0s"}, {"DB_CONNECT_TIMEOUT", "invalid"},
		{"DB_MAX_OPEN_CONNS", "0"}, {"DB_MAX_OPEN_CONNS", "invalid"},
		{"DB_MAX_IDLE_CONNS", "-1"}, {"DB_MAX_IDLE_CONNS", "26"}, {"DB_MAX_IDLE_CONNS", "invalid"},
		{"DB_CONN_MAX_LIFETIME", "-1s"}, {"DB_CONN_MAX_LIFETIME", "invalid"},
		{"DB_CONN_MAX_IDLE_TIME", "-1s"}, {"DB_CONN_MAX_IDLE_TIME", "invalid"},
	} {
		t.Run(tc.key+"="+tc.value, func(t *testing.T) {
			t.Setenv(tc.key, tc.value)
			_, err := config.Load()
			require.ErrorContains(t, err, tc.key)
		})
	}
}

func TestLoadMalformedDotEnv(t *testing.T) {
	cleanEnvironment(t)
	require.NoError(t, os.WriteFile(".env", []byte("WORKER_COUNT=\"unterminated"), 0600))
	_, err := config.Load()
	require.ErrorContains(t, err, "load .env")
}
