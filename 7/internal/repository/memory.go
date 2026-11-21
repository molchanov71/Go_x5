package repository

import (
	"errors"
	"slices"
	"sync"

	"example.com/lesson9practice/internal/model"
)

var ErrNotFound = errors.New("order not found")

type Memory struct {
	mu     sync.Mutex
	nextID int
	orders map[int]model.Order
}

func (m *Memory) All() ([]model.Order, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.orders == nil {
		return nil, errors.New("orders map does not exist")
	}
	keys := make([]int, 0, len(m.orders))
	for k := range m.orders {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	res := make([]model.Order, 0, len(m.orders))
	for _, id := range keys {
		res = append(res, m.orders[id])
	}
	return res, nil
}

func New() *Memory { return &Memory{nextID: 1, orders: make(map[int]model.Order)} }

func (m *Memory) Create(customer string) (model.Order, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	order := model.Order{ID: m.nextID, Customer: customer, Status: "new"}
	m.orders[order.ID] = order
	m.nextID++
	return order, nil
}
func (m *Memory) ByID(id int) (model.Order, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	order, ok := m.orders[id]
	if !ok {
		return model.Order{}, ErrNotFound
	}
	return order, nil
}
