package order

import "time"

type Status string

const (
	StatusNew        Status = "new"
	StatusProcessing Status = "processing"
	StatusCompleted  Status = "completed"
	StatusCancelled  Status = "cancelled"
)

type Item struct {
	ID       int64  `db:"id"       json:"id"       example:"1"        readonly:"true"`
	Name     string `db:"name"     json:"name"     example:"Keyboard" binding:"required"`
	Quantity int    `db:"quantity" json:"quantity" example:"2"        minimum:"1" binding:"required"`
	Price    int64  `db:"price"    json:"price"    example:"500"      minimum:"1" binding:"required"`
}

type StatusChange struct {
	ID        int64     `db:"id"         json:"id"         example:"1"`
	Status    Status    `db:"status"     json:"status"     example:"processing"`
	ChangedAt time.Time `db:"changed_at" json:"changed_at" format:"date-time" example:"2026-12-23T12:30:00Z"`
}

type Order struct {
	ID         int64          `db:"id"          json:"id"          example:"1"`
	Items      []Item         `                 json:"items"`
	TotalPrice int64          `db:"total_price" json:"total_price" example:"1000"`
	Status     Status         `db:"status"      json:"status"      example:"processing"`
	CreatedAt  time.Time      `db:"created_at"  json:"created_at"  format:"date-time" example:"2026-12-23T12:30:00Z"`
	History    []StatusChange `                 json:"history"`
}

type CreateOrderInput struct {
	Items []Item `json:"items" binding:"required,min=1"`
}

type UpdateStatusInput struct {
	Status Status `json:"status" binding:"required" example:"processing"`
}
