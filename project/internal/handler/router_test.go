package handler_test

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"order_service/internal/handler"
	"order_service/internal/order"
	"order_service/internal/repository/memory"
	"order_service/internal/service"
	"order_service/internal/utils"
)

type queueSpy []int64

func (q *queueSpy) Submit(id int64) { *q = append(*q, id) }

func request(t *testing.T, router http.Handler, method, path, body, contentType string, status int) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", contentType)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, status, w.Code, w.Body.String())
	require.Equal(t, "application/json", w.Header().Get("Content-Type"))
	require.True(t, json.Valid(w.Body.Bytes()))
	return w
}

func TestOrderLifecycle(t *testing.T) {
	var queue queueSpy
	router := handler.NewRouter(service.NewOrderServiceWithQueue(memory.NewOrderRepository(), &queue), slog.New(slog.DiscardHandler))
	const base = "/api/v1/orders"
	call := func(method, path, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		return request(t, router, method, base+path, body, "application/json", status)
	}
	created := call("POST", "", `{"items":[{"name":"Keyboard","quantity":2,"price":500}]}`, 201)
	require.Equal(t, base+"/1", created.Header().Get("Location"))
	var saved order.Order
	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &saved))
	require.Equal(t, int64(1), saved.ID)
	require.Equal(t, int64(1000), saved.TotalPrice)
	require.Equal(t, order.StatusNew, saved.Status)
	require.Equal(t, queueSpy{1}, queue)
	require.JSONEq(t, created.Body.String(), call("GET", "/1", "", 200).Body.String())
	require.JSONEq(t, "["+created.Body.String()+"]", call("GET", "", "", 200).Body.String())

	conflict := call("PATCH", "/1/status", `{"status":"completed"}`, 409)
	require.JSONEq(t, `{"error":"status transition is not allowed","code":"INVALID_STATUS_TRANSITION"}`, conflict.Body.String())
	updated := call("PATCH", "/1/status", `{"status":"processing"}`, 200)
	var result order.Order
	require.NoError(t, json.Unmarshal(updated.Body.Bytes(), &result))
	require.Equal(t, order.StatusProcessing, result.Status)
	var history []order.StatusChange
	require.NoError(t, json.Unmarshal(call("GET", "/1/history", "", 200).Body.Bytes(), &history))
	require.Len(t, history, 2)
	require.Equal(t, order.StatusNew, history[0].Status)
	require.Equal(t, order.StatusProcessing, history[1].Status)
	require.Equal(t, queueSpy{1}, queue)
}

func TestInvalidRequestsDoNotQueue(t *testing.T) {
	for _, tc := range []struct {
		name, method, path, body, media string
		status                          int
		code                            string
	}{
		{"malformed", "POST", "", `{`, "application/json", 400, "INVALID_JSON"},
		{"unknown field", "POST", "", `{"other":1}`, "application/json", 400, "INVALID_JSON"},
		{"multiple objects", "POST", "", `{} {}`, "application/json", 400, "INVALID_JSON"},
		{"empty order", "POST", "", `{"items":[]}`, "application/json", 400, "VALIDATION_ERROR"},
		{"too large", "POST", "", strings.Repeat(" ", utils.MaxBodyBytes) + "{}", "application/json", 413, "BODY_TOO_LARGE"},
		{"wrong type", "POST", "", "{}", "text/plain", 415, "UNSUPPORTED_MEDIA_TYPE"},
		{"missing", "GET", "/42", "", "", 404, "NOT_FOUND"},
		{"bad id", "GET", "/abc", "", "", 400, "INVALID_ID"},
		{"bad status", "PATCH", "/1/status", `{"status":"bad"}`, "application/json", 400, "VALIDATION_ERROR"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var queue queueSpy
			router := handler.NewRouter(service.NewOrderServiceWithQueue(memory.NewOrderRepository(), &queue), slog.New(slog.DiscardHandler))
			w := request(t, router, tc.method, "/api/v1/orders"+tc.path, tc.body, tc.media, tc.status)
			var response utils.ErrorResponse
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
			require.Equal(t, tc.code, response.Code)
			require.NotEmpty(t, response.Error)
			require.Empty(t, queue)
		})
	}
}
