package usersdb

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"usersdb/internal/testdb"

	"github.com/pressly/goose/v3"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	return openStoreAt(t, testdb.New(t, MigrationsFS))
}

func openStoreAt(t *testing.T, dsn string) *Store {
	t.Helper()
	s, err := Open(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestStoreCreateGetList(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	empty, err := s.ListUsers(ctx, 10)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty: %#v %v", empty, err)
	}
	u, err := s.CreateUser(ctx, "alice@lesson.local", "Alice")
	if err != nil {
		t.Fatal(err)
	}
	if u.ID <= 0 || u.Email != "alice@lesson.local" || u.CreatedAt.IsZero() {
		t.Fatalf("user: %+v", u)
	}
	got, err := s.GetUserByID(ctx, u.ID)
	if err != nil || got.Name != "Alice" {
		t.Fatalf("get: %+v %v", got, err)
	}
	list, err := s.ListUsers(ctx, 10)
	if err != nil || len(list) != 1 || list[0].ID != u.ID {
		t.Fatalf("list: %+v %v", list, err)
	}
	_, err = s.GetUserByID(ctx, -1)
	if !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("missing: %v", err)
	}
}

func TestStoreConcurrentDuplicate(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	const n = 8
	start := make(chan struct{})
	results := make(chan error, n)
	var wg sync.WaitGroup
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := s.CreateUser(ctx, "same@lesson.local", "Same")
			results <- err
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	ok, dups := 0, 0
	for err := range results {
		if err == nil {
			ok++
		} else if errors.Is(err, ErrEmailTaken) {
			dups++
		} else {
			t.Errorf("unexpected: %v", err)
		}
	}
	if ok != 1 || dups != n-1 {
		t.Fatalf("success=%d duplicate=%d", ok, dups)
	}
	var count int
	if err := s.DB().GetContext(ctx, &count, "SELECT count(*) FROM users"); err != nil || count != 1 {
		t.Fatalf("count=%d err=%v", count, err)
	}
}

func TestStoreCancelled(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.CreateUser(ctx, "cancel@lesson.local", "Cancel"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
	var n int
	if err := s.DB().Get(&n, "SELECT count(*) FROM users"); err != nil || n != 0 {
		t.Fatalf("rows=%d err=%v", n, err)
	}
}

func TestMigrationsDownUp(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	owner := createOwner(t, s, "before@lesson.local")
	if err := goose.DownContext(ctx, s.DB().DB, "migrations"); err != nil {
		t.Fatal(err)
	}
	var ok bool
	query := `
		SELECT to_regclass('tasks') IS NULL
		AND to_regclass('users') IS NOT NULL
	`

	if err := s.DB().GetContext(ctx, &ok, query); err != nil || !ok {
		t.Fatalf("down: %t %v", ok, err)
	}
	if got, err := s.GetUserByID(ctx, owner.ID); err != nil || got != owner {
		t.Fatalf("owner after down: %+v err=%v", got, err)
	}
	if err := goose.UpContext(ctx, s.DB().DB, "migrations"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateTask(ctx, owner.ID, "After"); err != nil {
		t.Fatal(err)
	}
}

func createOwner(t *testing.T, s *Store, email string) User {
	t.Helper()
	u, err := s.CreateUser(context.Background(), email, "Alice")
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestTaskLifecycle(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	u := createOwner(t, s, "owner@lesson.local")
	task, err := s.CreateTask(ctx, u.ID, "Check order")
	if err != nil {
		t.Fatal(err)
	}
	if task.ID <= 0 || task.UserID != u.ID || task.Title != "Check order" || task.Done || task.CreatedAt.IsZero() {
		t.Fatalf("created: %+v", task)
	}
	for _, done := range []bool{true, false} {
		task.Done = done
		updated, err := s.UpdateTaskDone(ctx, task.ID, done)
		if err != nil || updated != task {
			t.Fatalf("update: got %+v, want %+v, err=%v", updated, task, err)
		}
		got, err := s.GetTaskByID(ctx, task.ID)
		if err != nil || got != task {
			t.Fatalf("read: got %+v, want %+v, err=%v", got, task, err)
		}
	}
	if err := s.DeleteTask(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetTaskByID(ctx, task.ID); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("get deleted: %v", err)
	}
	if _, err := s.UpdateTaskDone(ctx, task.ID, true); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("update deleted: %v", err)
	}
	if err := s.DeleteTask(ctx, task.ID); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("delete twice: %v", err)
	}
}

func TestTaskConstraints(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	u := createOwner(t, s, "owner@lesson.local")
	if _, err := s.CreateTask(ctx, u.ID+1, "Missing owner"); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("missing owner: %v", err)
	}
	if _, err := s.CreateTask(ctx, u.ID, ""); err == nil {
		t.Fatal("accepted empty title")
	}
}

func TestListTasksByUserID(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	a := createOwner(t, s, "a@lesson.local")
	b := createOwner(t, s, "b@lesson.local")
	if _, err := s.CreateTask(ctx, b.ID, "Other owner"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.ListTasksByUserID(ctx, a.ID, 10); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty list: %#v err=%v", got, err)
	}
	first, err := s.CreateTask(ctx, a.ID, "First")
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.CreateTask(ctx, a.ID, "Second")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.ListTasksByUserID(ctx, a.ID, 1); err != nil || len(got) != 1 || got[0] != first {
		t.Fatalf("limit: %+v err=%v", got, err)
	}
	if got, err := s.ListTasksByUserID(ctx, a.ID, 10); err != nil || len(got) != 2 || got[0] != first || got[1] != second {
		t.Fatalf("owner/order: %+v err=%v", got, err)
	}
}

func TestStoreReopen(t *testing.T) {
	ctx := context.Background()
	dsn := testdb.New(t, MigrationsFS)
	s := openStoreAt(t, dsn)
	u := createOwner(t, s, "persist@lesson.local")
	task, err := s.CreateTask(ctx, u.ID, "Persist")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	reopened := openStoreAt(t, dsn)
	if got, err := reopened.GetUserByID(ctx, u.ID); err != nil || got != u {
		t.Fatalf("user after reopen: %+v err=%v", got, err)
	}
	if got, err := reopened.GetTaskByID(ctx, task.ID); err != nil || got != task {
		t.Fatalf("task after reopen: %+v err=%v", got, err)
	}
}
