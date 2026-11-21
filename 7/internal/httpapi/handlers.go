package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"example.com/lesson9practice/internal/model"
	"example.com/lesson9practice/internal/repository"
	"example.com/lesson9practice/internal/service"
	"example.com/lesson9practice/internal/utils"
)

type Orders interface {
	Create(string) (model.Order, error)
	ByID(int) (model.Order, error)
	All() ([]model.Order, error)
}
type API struct {
	orders Orders
	logger *slog.Logger
}

func New(orders Orders, logger *slog.Logger) *API { return &API{orders: orders, logger: logger} }

// status godoc
// @Summary Вернуть статус OK
// @Tags orders
// @Success 200 {object} StatusResponse
// @Produce json
// @Router /status [get]
func (a *API) status(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, 200, StatusResponse{Status: "ok"})
}

// createOrder godoc
// @Summary Создать заказ
// @Tags orders
// @Param in body CreateOrderRequest true "Имя покупателя"
// @Success 201 {object} OrderResponse
// @Header 201 {string} Location "/api/v1/orders/{id}"
// @Failure 400 {object} ErrorResponse
// @Failure 413 {object} ErrorResponse
// @Failure 415 {object} ErrorResponse
// @Failure 500 {object} ErrorResponse
// @Produce json
// @Router /orders [post]
func (a *API) createOrder(w http.ResponseWriter, r *http.Request) {
	// Указатель позволяет отличить null от объекта. Теги DTO сами не валидируют запрос.
	var in *CreateOrderRequest
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, err.status, err.message, err.code)
		return
	}
	if in == nil {
		writeError(w, 400, "body must be a JSON object", "INVALID_JSON")
		return
	}
	order, err := a.orders.Create(in.Customer)
	if errors.Is(err, service.ErrEmptyCustomer) {
		writeError(w, 400, "customer is required", "VALIDATION_ERROR")
		return
	}
	if err != nil {
		a.internalError(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/orders/"+strconv.Itoa(order.ID))
	writeJSON(w, 201, orderResponse(order))
}

// getOrder godoc
// @Summary Вернуть заказ
// @Tags orders
// @Param id path int true "ID заказа" minimum(1)
// @Success 200 {object} OrderResponse
// @Failure 400 {object} ErrorResponse
// @Failure 404 {object} ErrorResponse
// @Failure 500 {object} ErrorResponse
// @Produce json
// @Router /orders/{id} [get]
func (a *API) getOrder(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id <= 0 {
		writeError(w, 400, "id must be a positive integer", "INVALID_ID")
		return
	}
	order, err := a.orders.ByID(id)
	if errors.Is(err, repository.ErrNotFound) {
		writeError(w, 404, "order not found", "ORDER_NOT_FOUND")
		return
	}
	if err != nil {
		a.internalError(w, r, err)
		return
	}
	writeJSON(w, 200, orderResponse(order))
}

// getOrders godoc
// @Summary Вернуть заказы с пагинацией
// @Tags orders
// @Param limit query int false "Максимальная длина среза" minimum(1) maximum(100) default(20)
// @Param offset query int false "Смещение: индекс первого заказа" minimum(0) default(0)
// @Success 200 {object} []OrderResponse
// @Failure 400 {object} ErrorResponse
// @Failure 500 {object} ErrorResponse
// @Produce json
// @Router /orders [get]
func (a *API) getOrders(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := utils.ParsePagination(r)
	if !ok {
		writeError(w, 400, "invalid pagination query", "INVALID_QUERY")
		return
	}
	orders, err := a.orders.All()
	if err != nil {
		a.internalError(w, r, err)
		return
	}
	if offset >= len(orders) {
		writeJSON(w, http.StatusOK, orderSliceResponse([]model.Order{}))
		return
	}

	end := len(orders)
	if limit < len(orders)-offset {
		end = offset + limit
	}

	writeJSON(w, http.StatusOK, orderSliceResponse(orders[offset:end]))
}

func (a *API) internalError(w http.ResponseWriter, r *http.Request, err error) {
	a.logger.ErrorContext(r.Context(), "order operation failed", "error", err)
	writeError(w, 500, "internal server error", "INTERNAL_ERROR")
}
