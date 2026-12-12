package handlers

import "testing"

func TestValidOrder(t *testing.T) {
	for _, ok := range [][]orderedBeverage{nil, {}, {{Name: "Cola", Amount: 1}, {Name: "Mate", Amount: 99}}} {
		if !validOrder(ok) {
			t.Errorf("expected valid: %v", ok)
		}
	}
	for _, bad := range [][]orderedBeverage{{{Name: "Cola", Amount: 0}}, {{Name: "Cola", Amount: -20}}, {{Name: "Cola", Amount: 100}}, {{Name: "Cola", Amount: 1}, {Name: "Mate", Amount: -1}}} {
		if validOrder(bad) {
			t.Errorf("expected invalid: %v", bad)
		}
	}
}
