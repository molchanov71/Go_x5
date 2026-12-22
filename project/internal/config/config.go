package config

import (
    "errors"
	"fmt"
	"os"
	"strconv"
	"time"

    "github.com/joho/godotenv"
)

type Config struct {
	HTTPAddr        string
	ShutdownTimeout time.Duration
	Database        DatabaseConfig
	Worker          WorkerConfig
}

type DatabaseConfig struct {
	URL             string
	ConnectTimeout  time.Duration
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
	ConnMaxIdleTime time.Duration
}

type WorkerConfig struct {
	Count     int
	QueueSize int
	TaskDelay time.Duration
}

func envOrDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func envInt(key string, fallback int) (int, error) {
    value := os.Getenv(key)
    if value == "" {
        return fallback, nil
    }

    result, err := strconv.Atoi(value)
    if err != nil {
        return 0, fmt.Errorf("invalid %s: %w", key, err)
    }

    return result, nil
}

func envDuration(key string, fallback time.Duration) (time.Duration, error) {
    value := os.Getenv(key)
    if value == "" {
        return fallback, nil
    }

    result, err := time.ParseDuration(value)
    if err != nil {
        return 0, fmt.Errorf("invalid %s: %w", key, err)
    }

    return result, nil
}

func Load() (Config, error) {
    if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
        return Config{}, fmt.Errorf("load .env: %w", err)
    }

    var cfg Config
    var err error

    cfg.HTTPAddr = envOrDefault("HTTP_ADDR", ":8080")

    cfg.ShutdownTimeout, err = envDuration("SHUTDOWN_TIMEOUT", 10*time.Second)
    if err != nil {
        return Config{}, err
    }

    cfg.Database.URL = envOrDefault(
        "DATABASE_URL",
        "postgres://postgres:postgres@127.0.0.1:55414/order-service?sslmode=disable",
    )

    cfg.Database.ConnectTimeout, err = envDuration("DB_CONNECT_TIMEOUT", 15*time.Second)
    if err != nil {
        return Config{}, err
    }

    cfg.Database.MaxOpenConns, err = envInt("DB_MAX_OPEN_CONNS", 25)
    if err != nil {
        return Config{}, err
    }

    cfg.Database.MaxIdleConns, err = envInt("DB_MAX_IDLE_CONNS", 10)
    if err != nil {
        return Config{}, err
    }

    cfg.Database.ConnMaxLifetime, err = envDuration("DB_CONN_MAX_LIFETIME", 30*time.Minute)
    if err != nil {
        return Config{}, err
    }

    cfg.Database.ConnMaxIdleTime, err = envDuration("DB_CONN_MAX_IDLE_TIME", 5*time.Minute)
    if err != nil {
        return Config{}, err
    }

    cfg.Worker.Count, err = envInt("WORKER_COUNT", 3)
    if err != nil {
        return Config{}, err
    }

    cfg.Worker.QueueSize, err = envInt("WORKER_QUEUE_SIZE", 5)
    if err != nil {
        return Config{}, err
    }

    cfg.Worker.TaskDelay, err = envDuration("WORKER_TASK_DELAY", 10*time.Second)
    if err != nil {
        return Config{}, err
    }

    if err := cfg.Validate(); err != nil {
        return Config{}, err
    }

    return cfg, nil
}

func (c Config) Validate() error {
	switch {
	case c.Worker.Count <= 0:
		return fmt.Errorf("WORKER_COUNT must be positive")

	case c.Worker.QueueSize <= 0:
		return fmt.Errorf("WORKER_QUEUE_SIZE must be positive")

	case c.Worker.TaskDelay < 0:
		return fmt.Errorf("WORKER_TASK_DELAY must not be negative")

	case c.ShutdownTimeout <= 0:
		return fmt.Errorf("SHUTDOWN_TIMEOUT must be positive")

	case c.Database.ConnectTimeout <= 0:
		return fmt.Errorf("DB_CONNECT_TIMEOUT must be positive")

	case c.Database.MaxOpenConns <= 0:
        return fmt.Errorf("DB_MAX_OPEN_CONNS must be positive")

    case c.Database.MaxIdleConns < 0:
        return fmt.Errorf("DB_MAX_IDLE_CONNS must not be negative")

    case c.Database.MaxIdleConns > c.Database.MaxOpenConns:
        return fmt.Errorf("DB_MAX_IDLE_CONNS exceeds DB_MAX_OPEN_CONNS")

    case c.Database.ConnMaxLifetime < 0:
        return fmt.Errorf("DB_CONN_MAX_LIFETIME must not be negative")

    case c.Database.ConnMaxIdleTime < 0:
        return fmt.Errorf("DB_CONN_MAX_IDLE_TIME must not be negative")
	}
	return nil
}
