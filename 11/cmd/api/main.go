package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
	"unicode/utf8"

	"usersdb"
	_ "usersdb/docs" // Регистрирует спецификацию Swagger при запуске.

	"github.com/go-chi/chi/v5"
	"github.com/swaggo/http-swagger"
)

type CreateUserRequest struct {
	Email string `json:"email"`
	Name  string `json:"name"`
}

type CreateTaskRequest struct {
	UserID int64  `json:"user_id"`
	Title  string `json:"title"`
}

type UpdateTaskRequest struct {
	Done *bool `json:"done"`
}

type ErrorResponse struct {
	Error string `json:"error"`
}

func main() {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://postgres:postgres@127.0.0.1:55414/lesson14?sslmode=disable"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	store, err := usersdb.Open(ctx, dsn)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer store.Close()

	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	srv := &http.Server{Addr: addr, Handler: newRouter(store), ReadHeaderTimeout: 3 * time.Second}
	stop, cancelStop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancelStop()
	done := make(chan error, 1)
	go func() { log.Printf("api listening on %s", addr); done <- srv.ListenAndServe() }()
	select {
	case err := <-done:
		if !errors.Is(err, http.ErrServerClosed) {
			log.Printf("serve: %v", err)
		}
		return
	case <-stop.Done():
	}
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelShutdown()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown: %v", err)
		_ = srv.Close()
	}
	<-done
}

func newRouter(store *usersdb.Store) http.Handler {
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
			defer cancel()
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	})

	r.Post("/users", createUser(store))
	r.Get("/users", listUsers(store))
	r.Get("/users/{id}", getUser(store))

	r.Post("/tasks", createTask(store))
	r.Get("/tasks/{id}", getTask(store))
	r.Get("/tasks", listTasks(store))
	r.Patch("/tasks/{id}", updateTask(store))
	r.Delete("/tasks/{id}", deleteTask(store))

	r.Get("/swagger", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/swagger/index.html", http.StatusFound)
	})
	r.Get("/swagger/*", httpSwagger.Handler(httpSwagger.URL("doc.json")))

	return r
}

// createUser godoc 
// @Summary Создать пользователя
// @Tags users
// @Param req body CreateUserRequest true "Имя и почта пользователя"
// @Success 201 {object} usersdb.User
// @Failure 400 {object} ErrorResponse
// @Failure 409 {object} ErrorResponse
// @Failure 500 {object} ErrorResponse
// @Produce json
// @Router /users [post]
func createUser(store *usersdb.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req CreateUserRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid json"}`, http.StatusBadRequest)
			return
		}
		if req.Email == "" || req.Name == "" {
			http.Error(w, `{"error":"email and name are required"}`, http.StatusBadRequest)
			return
		}

		u, err := store.CreateUser(r.Context(), req.Email, req.Name)
		switch {
		case errors.Is(err, usersdb.ErrEmailTaken):
			http.Error(w, `{"error":"email already taken"}`, http.StatusConflict)
			return
		case err != nil:
			http.Error(w, `{"error":"internal"}`, http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusCreated, u)
	}
}

// getUser godoc
// @Summary Получить пользователя по id
// @Tags users
// @Param id path int true "ID пользователя" minimum(1)
// @Success 200 {object} usersdb.User
// @Failure 400 {object} ErrorResponse
// @Failure 404 {object} ErrorResponse
// @Failure 500 {object} ErrorResponse
// @Produce json
// @Router /users/{id} [get]
func getUser(store *usersdb.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
		if err != nil || id <= 0 {
			http.Error(w, `{"error":"invalid id"}`, http.StatusBadRequest)
			return
		}

		u, err := store.GetUserByID(r.Context(), id)
		switch {
		case errors.Is(err, usersdb.ErrUserNotFound):
			http.Error(w, `{"error":"user not found"}`, http.StatusNotFound)
			return
		case err != nil:
			http.Error(w, `{"error":"internal"}`, http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, u)
	}
}

// listUsers godoc
// @Summary Вывести пользователей
// @Tags users
// @Param limit query int false "Лимит числа пользователей" minimum(1) maximum(100) default(50)
// @Success 200 {object} []usersdb.User
// @Failure 500 {object} ErrorResponse
// @Produce json
// @Router /users [get]
func listUsers(store *usersdb.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		users, err := store.ListUsers(r.Context(), limit)
		if err != nil {
			http.Error(w, `{"error":"internal"}`, http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, users)
	}
}

// createTask godoc
// @Summary Создать задачу
// @Tags tasks
// @Param req body CreateTaskRequest true "Заголовок задачи и ID пользователя"
// @Success 201 {object} usersdb.Task
// @Failure 400 {object} ErrorResponse
// @Failure 422 {object} ErrorResponse
// @Failure 500 {object} ErrorResponse
// @Produce json
// @Router /tasks [post]
func createTask(store *usersdb.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req CreateTaskRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid json"}`, http.StatusBadRequest)
			return
		}
		if req.UserID <= 0 {
			http.Error(w, `{"error":"invalid user_id"}`, http.StatusBadRequest)
			return
		}
		if req.Title == "" {
			http.Error(w, `{"error":"title is required"}`, http.StatusBadRequest)
			return
		}
		if utf8.RuneCountInString(req.Title) > 64 {
			http.Error(w, `{"error":"title too long"}`, http.StatusBadRequest)
			return
		}

		t, err := store.CreateTask(r.Context(), req.UserID, req.Title)
		switch {
		case errors.Is(err, usersdb.ErrUserNotFound):
			http.Error(w, `{"error":"user not exists"}`, http.StatusUnprocessableEntity)
			return
		case err != nil:
			http.Error(w, `{"error":"internal"}`, http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusCreated, t)
	}
}

// getTask godoc
// @Summary Получить задачу по ID
// @Tags tasks
// @Param id path int true "ID задачи" minimum(1)
// @Success 200 {object} usersdb.Task
// @Failure 400 {object} ErrorResponse
// @Failure 404 {object} ErrorResponse
// @Failure 500 {object} ErrorResponse
// @Produce json
// @Router /tasks/{id} [get]
func getTask(store *usersdb.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
		if err != nil || id <= 0 {
			http.Error(w, `{"error":"invalid id"}`, http.StatusBadRequest)
			return
		}

		t, err := store.GetTaskByID(r.Context(), id)
		switch {
		case errors.Is(err, usersdb.ErrTaskNotFound):
			http.Error(w, `{"error":"task not found"}`, http.StatusNotFound)
			return
		case err != nil:
			http.Error(w, `{"error":"internal"}`, http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, t)
	}
}

// listTasks godoc
// @Summary Вывести задачи по ID пользователя
// @Tags tasks
// @Param user_id query int true "ID пользователя" minimum(1)
// @Param limit query int false "Лимит числа задач" minimum(1) maximum(100) default(50)
// @Success 200 {object} []usersdb.Task
// @Failure 400 {object} ErrorResponse
// @Failure 500 {object} ErrorResponse
// @Produce json
// @Router /tasks [get]
func listTasks(store *usersdb.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, err := strconv.ParseInt(r.URL.Query().Get("user_id"), 10, 64)
		if err != nil || userID <= 0 {
			http.Error(w, `{"error":"invalid id"}`, http.StatusBadRequest)
			return
		}

		limit, err := strconv.Atoi(r.URL.Query().Get("limit"))
		if err != nil || limit <= 0 || limit > 100 {
			limit = 50
		}

		tasks, err := store.ListTasksByUserID(r.Context(), userID, limit)
		if err != nil {
			http.Error(w, `{"error":"internal"}`, http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, tasks)
	}
}

// updateTask godoc
// @Summary Обновить статус задачи
// @Tags tasks
// @Param id path int true "ID задачи" minimum(1)
// @Param req body UpdateTaskRequest true "Состояние done"
// @Success 200 {object} usersdb.Task
// @Failure 400 {object} ErrorResponse
// @Failure 404 {object} ErrorResponse
// @Failure 500 {object} ErrorResponse
// @Produce json
// @Router /tasks/{id} [patch]
func updateTask(store *usersdb.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
		if err != nil || id <= 0 {
			http.Error(w, `{"error":"invalid id"}`, http.StatusBadRequest)
			return
		}
		var req UpdateTaskRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid json"}`, http.StatusBadRequest)
			return
		}
		if req.Done == nil {
			http.Error(w, `{"error":"done is required"}`, http.StatusBadRequest)
			return
		}
		t, err := store.UpdateTaskDone(r.Context(), id, *req.Done)
		switch {
		case errors.Is(err, usersdb.ErrTaskNotFound):
			http.Error(w, `{"error":"task not found"}`, http.StatusNotFound)
			return
		case err != nil:
			http.Error(w, `{"error":"internal"}`, http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, t)
	}
}

// deleteTask godoc
// @Summary Удалить задачу
// @Tags tasks
// @Param id path int true "ID задачи" minimum(1)
// @Success 204
// @Failure 400 {object} ErrorResponse
// @Failure 404 {object} ErrorResponse
// @Failure 500 {object} ErrorResponse
// @Router /tasks/{id} [delete]
func deleteTask(store *usersdb.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
		if err != nil || id <= 0 {
			http.Error(w, `{"error":"invalid id"}`, http.StatusBadRequest)
			return
		}
		err = store.DeleteTask(r.Context(), id)
		switch {
		case errors.Is(err, usersdb.ErrTaskNotFound):
			http.Error(w, `{"error":"task not found"}`, http.StatusNotFound)
			return
		case err != nil:
			http.Error(w, `{"error":"internal"}`, http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
