package handlers

import "testing"

func TestValidOrder(t *testing.T) {
	for _, ok := range [][]orderedBeverage{nil, {}, {{"Cola", 1}, {"Mate", 99}}} {
		if !validOrder(ok) {
			t.Errorf("expected valid: %v", ok)
		}
	}
	for _, bad := range [][]orderedBeverage{{{"Cola", 0}}, {{"Cola", -20}}, {{"Cola", 100}}, {{"Cola", 1}, {"Mate", -1}}} {
		if validOrder(bad) {
			t.Errorf("expected invalid: %v", bad)
		}
	}
}
