package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"usersdb"
	"usersdb/internal/testdb"
)

func request(t *testing.T, h http.Handler, method, path, body string, status int) string {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != status {
		t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, status, w.Body)
	}
	return w.Body.String()
}

func TestSwagger(t *testing.T) {
	h := newRouter(nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/swagger", nil))
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/swagger/index.html" {
		t.Fatalf("swagger redirect: %d %q", w.Code, w.Header().Get("Location"))
	}
	page := request(t, h, "GET", "/swagger/index.html", "", 200)
	if !strings.Contains(page, "doc.json") {
		t.Fatal("Swagger UI does not reference the API specification")
	}
	for _, file := range []string{"swagger-ui.css", "swagger-ui-bundle.js"} {
		if request(t, h, "GET", "/swagger/"+file, "", 200) == "" {
			t.Fatalf("empty Swagger asset: %s", file)
		}
	}
	var spec struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	body := request(t, h, "GET", "/swagger/doc.json", "", 200)
	if err := json.Unmarshal([]byte(body), &spec); err != nil {
		t.Fatal(err)
	}
	for path, methods := range map[string][]string{
		"/users": {"get", "post"}, "/users/{id}": {"get"},
		"/tasks": {"get", "post"}, "/tasks/{id}": {"get", "patch", "delete"},
	} {
		for _, method := range methods {
			if spec.Paths[path][method] == nil {
				t.Errorf("missing Swagger operation: %s %s", method, path)
			}
		}
	}
}

func TestInvalidTaskRequests(t *testing.T) {
	// Invalid requests must be rejected before accessing the database.
	h := newRouter(nil)
	for _, tc := range []struct{ method, path, body string }{
		{"GET", "/tasks/abc", ""},
		{"GET", "/tasks/0", ""},
		{"GET", "/tasks", ""},
		{"GET", "/tasks?user_id=-1", ""},
		{"POST", "/tasks", "{"},
		{"POST", "/tasks", `{"title":"Test"}`},
		{"POST", "/tasks", `{"user_id":1,"title":""}`},
		{"PATCH", "/tasks/-1", `{"done":true}`},
		{"PATCH", "/tasks/1", `{}`},
		{"PATCH", "/tasks/1", `{"done":null}`},
		{"PATCH", "/tasks/1", `{"done":"false"}`},
		{"DELETE", "/tasks/0", ""},
	} {
		t.Run(tc.method+" "+tc.path+" "+tc.body, func(t *testing.T) {
			request(t, h, tc.method, tc.path, tc.body, 400)
		})
	}
}

func TestTaskRoutes(t *testing.T) {
	ctx := context.Background()
	s, err := usersdb.Open(ctx, testdb.New(t, usersdb.MigrationsFS))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	h := newRouter(s)
	u, err := s.CreateUser(ctx, "owner@lesson.local", "Owner")
	if err != nil {
		t.Fatal(err)
	}
	list := fmt.Sprintf("/tasks?user_id=%d", u.ID)
	if body := request(t, h, "GET", list, "", 200); strings.TrimSpace(body) != "[]" {
		t.Fatalf("empty list: %q", body)
	}
	payload := func(id int64) string { return fmt.Sprintf(`{"user_id":%d,"title":"Test"}`, id) }
	if body := request(t, h, "POST", "/tasks", payload(u.ID+1), 422); !json.Valid([]byte(body)) {
		t.Fatalf("invalid error response: %q", body)
	}
	decodeTask := func(body string) usersdb.Task {
		t.Helper()
		var task usersdb.Task
		if err := json.Unmarshal([]byte(body), &task); err != nil {
			t.Fatal(err)
		}
		return task
	}
	task := decodeTask(request(t, h, "POST", "/tasks", payload(u.ID), 201))
	if task.ID <= 0 || task.UserID != u.ID || task.Title != "Test" || task.Done || task.CreatedAt.IsZero() {
		t.Fatalf("created: %+v", task)
	}
	path := fmt.Sprintf("/tasks/%d", task.ID)
	for _, done := range []bool{true, false} {
		task.Done = done
		body := fmt.Sprintf(`{"done":%t}`, done)
		if got := decodeTask(request(t, h, "PATCH", path, body, 200)); got != task {
			t.Fatalf("patch: %+v", got)
		}
		if got := decodeTask(request(t, h, "GET", path, "", 200)); got != task {
			t.Fatalf("get: %+v", got)
		}
	}
	if body := request(t, h, "DELETE", path, "", 204); body != "" {
		t.Fatalf("204 body: %q", body)
	}
	request(t, h, "GET", path, "", 404)
	request(t, h, "PATCH", path, `{"done":true}`, 404)
	request(t, h, "DELETE", path, "", 404)

	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	request(t, h, "GET", path, "", 500)
}

func TestTaskListLimit(t *testing.T) {
	ctx := context.Background()
	s, err := usersdb.Open(ctx, testdb.New(t, usersdb.MigrationsFS))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	u, err := s.CreateUser(ctx, "list@lesson.local", "Owner")
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.DB().ExecContext(ctx, "INSERT INTO tasks (user_id,title) SELECT $1, 'Test' FROM generate_series(1,101)", u.ID)
	if err != nil {
		t.Fatal(err)
	}
	h := newRouter(s)
	for _, tc := range []struct {
		query string
		want  int
	}{
		{"", 50}, {"&limit=1", 1}, {"&limit=100", 100}, {"&limit=0", 50}, {"&limit=101", 50}, {"&limit=abc", 50},
	} {
		path := fmt.Sprintf("/tasks?user_id=%d%s", u.ID, tc.query)
		body := request(t, h, "GET", path, "", 200)
		var tasks []usersdb.Task
		if err := json.Unmarshal([]byte(body), &tasks); err != nil || len(tasks) != tc.want {
			t.Fatalf("%s: got %d, want %d, err=%v", path, len(tasks), tc.want, err)
		}
	}
}
