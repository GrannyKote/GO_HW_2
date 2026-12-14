package domain

import (
	"errors"
	"math"
	"strings"
	"time"
)

// Cents rejects values PostgreSQL NUMERIC(14,2) would round or overflow.
func Cents(value float64) (int64, error) {
	if math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 || value > 999999999999.99 {
		return 0, errors.New("amount must be positive and at most 999999999999.99")
	}
	rounded := math.Round(value * 100)
	if value != rounded/100 {
		return 0, errors.New("amount must have at most two decimal places")
	}
	return int64(rounded), nil
}

// Validatable describes types that can validate their own fields.
type Validatable interface {
	Validate() error
}

// CheckValid runs validation for any Validatable value (polymorphic helper).
func CheckValid(v Validatable) error {
	return v.Validate()
}

// Validate checks transaction fields before persistence.
func (t Transaction) Validate() error {
	if _, err := Cents(t.Amount); err != nil {
		return err
	}
	if strings.TrimSpace(t.Category) == "" || len(t.Category) > 100 {
		return errors.New("transaction category must not be empty")
	}
	if parsed, err := time.Parse("2006-01-02", t.Date); err != nil || parsed.Year() < 1 {
		return errors.New("transaction date must be YYYY-MM-DD")
	}
	if len(t.Description) > 2000 {
		return errors.New("description must not exceed 2000 bytes")
	}
	return nil
}

// Validate checks budget fields before persistence.
func (b Budget) Validate() error {
	if strings.TrimSpace(b.Category) == "" || len(b.Category) > 100 {
		return errors.New("budget category must not be empty")
	}
	if _, err := Cents(b.Limit); err != nil {
		return err
	}
	return nil
}
