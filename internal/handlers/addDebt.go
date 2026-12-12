package handlers

import (
	"deltapay/internal/models"
	"deltapay/internal/services"
	"errors"
	"net/http"
	"encoding/json"
)

type AddOrderHandler struct {
	db services.Database
}

type orderedBeverage = models.OrderItem

type order struct {
	Beverages []orderedBeverage
	R_floor int
	R_nr int
}

func NewAddOrderHandler(db services.Database) *AddOrderHandler {
	h := &AddOrderHandler{db: db}	
	return h
}

func (h *AddOrderHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var order order 
	if err := json.NewDecoder(r.Body).Decode(&order); err != nil {
		http.Error(w, "Bad request: "+err.Error(), http.StatusBadRequest)
		return
	}

	if !validOrder(order.Beverages) {
		http.Error(w, "Bad request: each Amount must be 1-99", http.StatusBadRequest)
		return
	}

	err := h.db.AddOrder(order.Beverages, order.R_floor, order.R_nr)
	if errors.Is(err, services.ErrUnknownOrderItem) {
		http.Error(w, "Bad request: "+err.Error(), http.StatusBadRequest)
		return
	}
	if err != nil {
		http.Error(w, "Internal Server Error: "+err.Error(), http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}


// validOrder checks every item before anything is inserted; the kiosk UI caps each drink at 99.
// An empty list is valid (no-op), matching the kiosk's existing empty-submit behaviour.
func validOrder(beverages []orderedBeverage) bool {
	for _, b := range beverages {
		if b.Amount < 1 || b.Amount > 99 {
			return false
		}
	}
	return true
}
