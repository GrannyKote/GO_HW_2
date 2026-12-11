package domain

import "fmt"

// Transaction represents a financial transaction.
type Transaction struct {
	ID          int
	Amount      float64
	Category    string
	Description string
	Date        string
}

// Budget holds a spending limit for a category.
type Budget struct {
	Category string  `json:"Category"`
	Limit    float64 `json:"Limit"`
}

// String formats a transaction for console output.
func (t Transaction) String() string {
	return fmt.Sprintf("ID=%d Amount=%.2f Category=%q Description=%q Date=%s",
		t.ID, t.Amount, t.Category, t.Description, t.Date)
}
