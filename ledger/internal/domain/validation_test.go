package domain

import (
	"math"
	"testing"
)

func TestMoneyAndTransactionValidation(t *testing.T) {
	for _, value := range []float64{0, -1, math.NaN(), math.Inf(1), 0.001, 0.010000001, 1000000000000} {
		if _, err := Cents(value); err == nil {
			t.Fatalf("accepted %v", value)
		}
	}
	for _, value := range []float64{0.01, 0.1, 0.29, 999999999999.99} {
		if _, err := Cents(value); err != nil {
			t.Fatalf("rejected %v: %v", value, err)
		}
	}
	for _, tc := range []struct {
		date, category string
		valid          bool
	}{{"2026-02-28", "food", true}, {"2026-02-30", "food", false}, {"", "food", false}, {"2026-01-01", "  ", false}} {
		err := (Transaction{Amount: 1, Date: tc.date, Category: tc.category}).Validate()
		if (err == nil) != tc.valid {
			t.Fatalf("%+v: %v", tc, err)
		}
	}
}
