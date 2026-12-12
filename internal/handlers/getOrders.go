package handlers

import (
	"deltapay/internal/services"
	"encoding/json"
	"net/http"
	"strconv"
	"time"
)

type pageNumber struct{
	Nr int
}

type GetOrdersHandler struct {
	db services.Database
}

func NewGetOrdersHandler(db services.Database) *GetOrdersHandler {
	h := &GetOrdersHandler{db: db}	
	return h
}

func (h *GetOrdersHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	pageStr := r.URL.Query().Get("Nr")
	pageNr, err := strconv.Atoi(pageStr)
	if err != nil {
		pageNr = 1
	}
	q := r.URL.Query()
	// from/to are UTC instants (RFC 3339, computed by the browser from the local
	// date inputs), so local-day bounds are right whatever TZ the server runs in.
	var bounds [2]string
	for i, k := range []string{"from", "to"} {
		if v := q.Get(k); v != "" {
			t, err := time.Parse(time.RFC3339, v)
			if err != nil {
				http.Error(w, "Bad Request: invalid "+k, http.StatusBadRequest)
				return
			}
			bounds[i] = t.UTC().Format(time.DateTime) // o.date format
		}
	}
	orders, err := h.db.GetOrders(pageNr, q.Get("sort"), q.Get("dir") == "desc", q.Get("paid"), q.Get("name"), bounds[0], bounds[1])
	if err != nil {
		http.Error(w, "Internal Server Error: "+err.Error(), http.StatusInternalServerError)
		return
	}

	response := map[string]any{
		"orders": orders,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}
