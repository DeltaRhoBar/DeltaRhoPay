package handlers

import "testing"

func TestValidTelephone(t *testing.T) {
	valid := []string{"+4915112345678", "+49 151 12345678", "0049151-1234-5678", "+1 415 555 0100"}
	invalid := []string{"", "123", "015112345678", "15112345678", "4915112345678", "+0151123456", "+49151abc45678", "+491511234567890123"}
	for _, tel := range valid {
		if !validTelephone(tel) {
			t.Errorf("expected valid: %q", tel)
		}
	}
	for _, tel := range invalid {
		if validTelephone(tel) {
			t.Errorf("expected invalid: %q", tel)
		}
	}
}
