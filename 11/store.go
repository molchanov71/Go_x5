package usersdb

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/jmoiron/sqlx"
)

type Store struct{ db *sqlx.DB }

func Open(ctx context.Context, dsn string) (*Store, error) {
	db, err := sqlx.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30*time.Minute)
	pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) DB() *sqlx.DB { return s.db }

func (s *Store) CreateUser(ctx context.Context, email, name string) (User, error) {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer tx.Rollback()

	var u User
	query := `
		INSERT INTO users (email, name)
		VALUES ($1, $2)
		RETURNING id, email, name, created_at
	`
	err = tx.QueryRowxContext(ctx, query, email, name).StructScan(&u)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "users_email_key" {
			return User{}, ErrEmailTaken
		}

		return User{}, err
	}
	if err := tx.Commit(); err != nil {
		return User{}, err
	}
	return u, nil
}

func (s *Store) GetUserByID(ctx context.Context, id int64) (User, error) {
	var u User

	query := `
		SELECT id, email, name, created_at
		FROM users
		WHERE id = $1
	`

	err := s.db.GetContext(ctx, &u, query, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return User{}, ErrUserNotFound
		}
		return User{}, err
	}
	return u, nil
}

func (s *Store) ListUsers(ctx context.Context, limit int) ([]User, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}

	users := make([]User, 0, limit)

	query := `
        SELECT id, email, name, created_at
        FROM users
        ORDER BY id ASC
        LIMIT $1
    `

	err := s.db.SelectContext(ctx, &users, query, limit)
	if err != nil {
		return nil, err
	}

	return users, nil
}

func (s *Store) CreateTask(ctx context.Context, userID int64, title string) (Task, error) {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return Task{}, err
	}
	defer tx.Rollback()
	var t Task
	query := `
		INSERT INTO tasks (user_id, title)
		VALUES ($1, $2)
		RETURNING id, user_id, title, done, created_at
	`
	err = tx.QueryRowxContext(ctx, query, userID, title).StructScan(&t)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" && pgErr.ConstraintName == "tasks_user_id_fkey" {
			return Task{}, ErrUserNotFound
		}
		return Task{}, err
	}
	if err = tx.Commit(); err != nil {
		return Task{}, err
	}
	return t, nil
}

func (s *Store) GetTaskByID(ctx context.Context, id int64) (Task, error) {
	var t Task

	query := `
		SELECT id, user_id, title, done, created_at
		FROM tasks
		WHERE id = $1
	`

	err := s.db.GetContext(ctx, &t, query, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Task{}, ErrTaskNotFound
		}
		return Task{}, err
	}
	return t, nil
}

func (s *Store) ListTasksByUserID(ctx context.Context, userID int64, limit int) ([]Task, error) {
	tasks := make([]Task, 0)

	query := `
        SELECT id, user_id, title, done, created_at
        FROM tasks
        WHERE user_id = $1
		ORDER BY id
		LIMIT $2
    `

	err := s.db.SelectContext(ctx, &tasks, query, userID, limit)
	if err != nil {
		return nil, err
	}

	return tasks, nil
}

func (s *Store) UpdateTaskDone(ctx context.Context, id int64, done bool) (Task, error) {
	var t Task

	query := `
		UPDATE tasks
		SET done = $1
		WHERE id = $2
		RETURNING id, user_id, title, done, created_at
	`

	err := s.db.GetContext(ctx, &t, query, done, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Task{}, ErrTaskNotFound
		}
		return Task{}, err
	}
	return t, nil
}

func (s *Store) DeleteTask(ctx context.Context, id int64) error {
	query := `
		DELETE FROM tasks
		WHERE id = $1
	`

	result, err := s.db.ExecContext(ctx, query, id)
	if err != nil {
		return err
	}

	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}

	if rows == 0 {
		return ErrTaskNotFound
	}

	return nil
}
