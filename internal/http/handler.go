package http

import (
	"encoding/json"
	"net/http"

	"github.com/DacioSB/booking-service/internal/booking"
)

type Handler struct {
	service *booking.Service
}

func NewHandler(service *booking.Service) *Handler  {
	return &Handler{service: service}
}

func (h *Handler) CreateBooking(w http.ResponseWriter, req *http.Request) {
	var bRequest booking.BookingRequest
	if err := json.NewDecoder(req.Body).Decode(&bRequest); err != nil {
		http.Error(w, "Invalid request payload", http.StatusBadRequest)
		return
	}
	booking, err := h.service.NewBooking(req.Context(), bRequest)
	if err != nil {
		http.Error(w, "Failed to create booking", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(booking)
}