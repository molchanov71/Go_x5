package httpapi

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"example.com/lesson9practice/internal/repository"
	"example.com/lesson9practice/internal/service"
)

func newHandler() http.Handler {
	return New(service.New(repository.New()), slog.New(slog.NewTextHandler(io.Discard, nil))).Handler()
}

func request(handler http.Handler, method, path, body, contentType string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w
}

func TestCreateAndReadOrder(t *testing.T) {
	handler := newHandler()
	created := request(handler, "POST", "/api/v1/orders", `{"customer":"  Алиса  "}`, "application/json")
	if created.Code != 201 {
		t.Fatalf("create status=%d body=%s", created.Code, created.Body)
	}
	if got := created.Header().Get("Location"); got != "/api/v1/orders/1" {
		t.Fatalf("Location=%q", got)
	}
	var order OrderResponse
	if err := json.Unmarshal(created.Body.Bytes(), &order); err != nil {
		t.Fatal(err)
	}
	if order.ID != 1 || order.Customer != "Алиса" || order.Status != "new" {
		t.Fatalf("unexpected order: %+v", order)
	}
	read := request(handler, "GET", created.Header().Get("Location"), "", "")
	if read.Code != 200 || read.Body.String() != created.Body.String() {
		t.Fatalf("read status=%d body=%s", read.Code, read.Body)
	}
	// Повторный заказ одного клиента разрешён: имя не является уникальным ключом.
	again := request(handler, "POST", "/api/v1/orders", `{"customer":"Алиса"}`, "application/json")
	if again.Code != 201 || again.Header().Get("Location") != "/api/v1/orders/2" {
		t.Fatalf("second create status=%d Location=%q", again.Code, again.Header().Get("Location"))
	}
}

func TestErrorsKeepJSONContract(t *testing.T) {
	tests := []struct {
		name, method, path, body, contentType string
		status                                int
		code                                  string
	}{
		{"invalid id", "GET", "/api/v1/orders/abc", "", "", 400, "INVALID_ID"},
		{"zero id", "GET", "/api/v1/orders/0", "", "", 400, "INVALID_ID"},
		{"missing order", "GET", "/api/v1/orders/123", "", "", 404, "ORDER_NOT_FOUND"},
		{"missing route", "GET", "/api/v1/missing", "", "", 404, "ROUTE_NOT_FOUND"},
		{"wrong method", "PUT", "/api/v1/orders/1", "", "", 405, "METHOD_NOT_ALLOWED"},
		{"empty customer", "POST", "/api/v1/orders", `{"customer":" "}`, "application/json", 400, "VALIDATION_ERROR"},
		{"null body", "POST", "/api/v1/orders", `null`, "application/json", 400, "INVALID_JSON"},
		{"wrong type", "POST", "/api/v1/orders", `{"customer":42}`, "application/json", 400, "INVALID_JSON"},
		{"unknown field", "POST", "/api/v1/orders", `{"customer":"Алиса","status":"paid"}`, "application/json", 400, "INVALID_JSON"},
		{"second JSON", "POST", "/api/v1/orders", `{"customer":"Алиса"} {}`, "application/json", 400, "INVALID_JSON"},
		{"wrong media type", "POST", "/api/v1/orders", `{"customer":"Алиса"}`, "text/plain", 415, "UNSUPPORTED_MEDIA_TYPE"},
		{"large body", "POST", "/api/v1/orders", `{"customer":"` + strings.Repeat("a", 1100) + `"}`, "application/json", 413, "BODY_TOO_LARGE"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := request(newHandler(), tt.method, tt.path, tt.body, tt.contentType)
			if w.Code != tt.status {
				t.Fatalf("status=%d want=%d body=%s", w.Code, tt.status, w.Body)
			}
			if got := w.Header().Get("Content-Type"); got != "application/json" {
				t.Fatalf("Content-Type=%q", got)
			}
			var out ErrorResponse
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
			if out.Code != tt.code || out.Error == "" {
				t.Fatalf("unexpected error: %+v", out)
			}
		})
	}
}

func TestUnsupportedMethodDescribesAllowedMethods(t *testing.T) {
	handler := newHandler()
	for _, tt := range []struct{ method, path, allow string }{
		{"DELETE", "/api/v1/orders/1", "GET, HEAD"},
		{"POST", "/api/v1/status", "GET, HEAD"},
	} {
		w := request(handler, tt.method, tt.path, "", "")
		if w.Code != 405 || w.Header().Get("Allow") != tt.allow {
			t.Errorf("%s %s: status=%d Allow=%q", tt.method, tt.path, w.Code, w.Header().Get("Allow"))
		}
	}
}

func TestStatus(t *testing.T) {
	w := request(newHandler(), "GET", "/api/v1/status", "", "")
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"status":"ok"}` {
		t.Fatalf("status=%d body=%s", w.Code, w.Body)
	}
}

func TestGetOrdersEmpty(t *testing.T) {
	w := request(newHandler(), http.MethodGet, "/api/v1/orders", "", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body)
	}
	if got := w.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type=%q", got)
	}
	if got := strings.TrimSpace(w.Body.String()); got != "[]" {
		t.Fatalf("body=%q, want []", got)
	}
}

func TestGetOrdersPagination(t *testing.T) {
	handler := newHandler()
	customers := []string{"Алиса", "Борис", "Виктор"}
	for _, customer := range customers {
		createTestOrder(t, handler, customer)
	}

	tests := []struct {
		name    string
		query   string
		wantIDs []int
	}{
		{name: "first page", query: "?limit=2&offset=0", wantIDs: []int{1, 2}},
		{name: "second page", query: "?limit=1&offset=1", wantIDs: []int{2}},
		{name: "partial last page", query: "?limit=2&offset=2", wantIDs: []int{3}},
		{name: "page after last", query: "?limit=2&offset=3", wantIDs: []int{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			orders := getTestOrders(t, handler, tt.query)
			gotIDs := make([]int, len(orders))
			for i, order := range orders {
				gotIDs[i] = order.ID
				if order.Customer != customers[order.ID-1] || order.Status != "new" {
					t.Fatalf("unexpected order: %+v", order)
				}
			}
			if !slices.Equal(gotIDs, tt.wantIDs) {
				t.Fatalf("IDs=%v, want %v", gotIDs, tt.wantIDs)
			}
		})
	}
}

func TestGetOrdersDefaultLimit(t *testing.T) {
	handler := newHandler()
	for i := 1; i <= 21; i++ {
		createTestOrder(t, handler, strconv.Itoa(i))
	}

	firstPage := getTestOrders(t, handler, "")
	if len(firstPage) != 20 {
		t.Fatalf("first page length=%d, want 20", len(firstPage))
	}
	for i, order := range firstPage {
		if order.ID != i+1 {
			t.Fatalf("first page order %d has ID=%d", i, order.ID)
		}
	}

	secondPage := getTestOrders(t, handler, "?offset=20")
	if len(secondPage) != 1 || secondPage[0].ID != 21 {
		t.Fatalf("second page=%+v, want order 21", secondPage)
	}
}

func TestGetOrdersRejectsInvalidQuery(t *testing.T) {
	tests := []struct {
		name  string
		query string
	}{
		{name: "empty limit", query: "?limit="},
		{name: "empty offset", query: "?offset="},
		{name: "letters in limit", query: "?limit=abc"},
		{name: "letters in offset", query: "?offset=abc"},
		{name: "negative limit", query: "?limit=-1"},
		{name: "negative offset", query: "?offset=-1"},
		{name: "zero limit", query: "?limit=0"},
		{name: "limit above maximum", query: "?limit=101"},
		{name: "limit overflows int", query: "?limit=9999999999999999999999999999999999999999"},
		{name: "offset overflows int", query: "?offset=9999999999999999999999999999999999999999"},
		{name: "repeated limit", query: "?limit=1&limit=2"},
		{name: "repeated offset", query: "?offset=0&offset=1"},
		{name: "unknown parameter", query: "?unknown=1"},
		{name: "unknown parameter beside valid one", query: "?limit=1&unknown=1"},
		{name: "decimal limit", query: "?limit=1.5"},
		{name: "signed limit", query: "?limit=%2B1"},
		{name: "signed offset", query: "?offset=%2B1"},
		{name: "invalid query separator", query: "?limit=1;offset=2"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := request(newHandler(), http.MethodGet, "/api/v1/orders"+tt.query, "", "")
			if w.Code != http.StatusBadRequest {
				t.Fatalf("status=%d body=%s", w.Code, w.Body)
			}
			var out ErrorResponse
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
			if out.Code != "INVALID_QUERY" || out.Error == "" {
				t.Fatalf("unexpected error: %+v", out)
			}
		})
	}
}

func TestGetOrdersLargeOffset(t *testing.T) {
	handler := newHandler()
	createTestOrder(t, handler, "Алиса")
	maxInt := int(^uint(0) >> 1)
	path := "/api/v1/orders?limit=100&offset=" + strconv.Itoa(maxInt)

	w := request(handler, http.MethodGet, path, "", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body)
	}
	if got := strings.TrimSpace(w.Body.String()); got != "[]" {
		t.Fatalf("body=%q, want []", got)
	}
}

func createTestOrder(t *testing.T, handler http.Handler, customer string) OrderResponse {
	t.Helper()
	w := request(handler, http.MethodPost, "/api/v1/orders", `{"customer":"`+customer+`"}`, "application/json")
	if w.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", w.Code, w.Body)
	}
	var order OrderResponse
	if err := json.Unmarshal(w.Body.Bytes(), &order); err != nil {
		t.Fatal(err)
	}
	return order
}

func getTestOrders(t *testing.T, handler http.Handler, query string) []OrderResponse {
	t.Helper()
	w := request(handler, http.MethodGet, "/api/v1/orders"+query, "", "")
	if w.Code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", w.Code, w.Body)
	}
	var orders []OrderResponse
	if err := json.Unmarshal(w.Body.Bytes(), &orders); err != nil {
		t.Fatal(err)
	}
	return orders
}
