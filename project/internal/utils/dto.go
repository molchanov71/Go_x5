package utils

type ErrorResponse struct {
	Error string `json:"error" example:"invalid order" binding:"required"`
	Code  string `json:"code" example:"VALIDATION_ERROR" binding:"required"`
}

type StatusResponse struct {
	Status string `json:"status" example:"ok" binding:"required"`
}
