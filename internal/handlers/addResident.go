package handlers

import (
	"deltapay/internal/services"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
)

// international format with explicit country code: +49... or 0049..., max 15 digits (E.164)
var telephoneRe = regexp.MustCompile(`^(\+|00)[1-9]\d{6,14}$`)

const telephoneError = "Bad request: telephone must include a country code, e.g. +49 151 12345678"

func validTelephone(tel string) bool {
	return telephoneRe.MatchString(strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(tel))
}

type AddResidentHandler struct {
	db services.Database
}

type newResident struct {
	R_floor int
	R_nr int
	Name string
	Telephone string
}

func NewAddResidentHandler(db services.Database) *AddResidentHandler {
	h := &AddResidentHandler{db: db}	
	return h
}

func (h *AddResidentHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var resident newResident
	if err := json.NewDecoder(r.Body).Decode(&resident); err != nil {
		http.Error(w, "Bad request: "+err.Error(), http.StatusBadRequest)
		return
	}
	if !validTelephone(resident.Telephone) {
		http.Error(w, telephoneError, http.StatusBadRequest)
		return
	}

	occupied, err := h.db.AddResidentIfNotOccupied(resident.R_floor, resident.R_nr, resident.Name, resident.Telephone)
	if err != nil {
		http.Error(w, "Internal Server Error: "+err.Error(), http.StatusInternalServerError)
		return
	}

	response := map[string]interface{}{
		"occupied": occupied,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}
