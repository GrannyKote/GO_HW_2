package domain

import (
	"context"
	"errors"
)

var ErrBudgetExceeded = errors.New("budget exceeded")
var ErrNotFound = errors.New("budget not found")

type ValidationError struct{ Err error }

func (e ValidationError) Error() string { return e.Err.Error() }
func (e ValidationError) Unwrap() error { return e.Err }

type BudgetRepository interface {
	SetBudget(Budget) error
	GetBudget(string) (Budget, error)
	ListBudgets() ([]Budget, error)
}
type ExpenseRepository interface {
	AddTransaction(Transaction) (Transaction, error)
	ListTransactions() ([]Transaction, error)
	SumByCategory(string) (float64, error)
}
type ReportRepository interface {
	GetReportSummary(context.Context, string, string) (ReportSummary, error)
}

// ReportCategoryRow is spending aggregated for one category.
type ReportCategoryRow struct {
	Category string  `json:"category"`
	Total    float64 `json:"total"`
}

// ReportSummary is an expenses report for a date range.
type ReportSummary struct {
	From       string              `json:"from"`
	To         string              `json:"to"`
	Categories []ReportCategoryRow `json:"categories"`
	GrandTotal float64             `json:"grand_total"`
}
