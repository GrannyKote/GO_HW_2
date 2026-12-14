package domain

import (
	"context"
	"errors"
	"time"
)

var ErrBudgetExceeded = errors.New("budget exceeded")
var ErrNotFound = errors.New("budget not found")

type ValidationError struct{ Err error }

func (e ValidationError) Error() string { return e.Err.Error() }
func (e ValidationError) Unwrap() error { return e.Err }

type BudgetRepository interface {
	SetBudget(context.Context, Budget) error
	GetBudget(context.Context, string) (Budget, error)
	ListBudgets(context.Context) ([]Budget, error)
}
type ExpenseRepository interface {
	AddTransaction(context.Context, Transaction) (Transaction, error)
	ListTransactions(context.Context) ([]Transaction, error)
	SumByCategory(context.Context, string) (float64, error)
}
type ReportRepository interface {
	ListCategories(context.Context, time.Time, time.Time) ([]string, error)
	SumForPeriod(context.Context, string, time.Time, time.Time) (float64, error)
}

// ReportCategoryRow is spending aggregated for one category.
type ReportCategoryRow struct {
	Category      string  `json:"category"`
	Total         float64 `json:"total"`
	Budget        float64 `json:"budget"`
	BudgetPercent float64 `json:"budget_percent"`
}

// ReportSummary is an expenses report for a date range.
type ReportSummary struct {
	From       string              `json:"from"`
	To         string              `json:"to"`
	Categories []ReportCategoryRow `json:"categories"`
	GrandTotal float64             `json:"grand_total"`
}
