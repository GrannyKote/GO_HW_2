package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"ledger/internal/domain"
	"sync"
	"time"
)

type Transaction = domain.Transaction
type Budget = domain.Budget
type ReportSummary = domain.ReportSummary

var ErrBudgetExceeded = domain.ErrBudgetExceeded

type ValidationError = domain.ValidationError
type Service interface {
	SetBudget(Budget) error
	ListBudgets() ([]Budget, error)
	AddTransaction(Transaction) (Transaction, error)
	ListTransactions() ([]Transaction, error)
	GetReportSummary(context.Context, string, string) (ReportSummary, error)
	LoadBudgets(io.Reader) error
}
type application struct {
	budgets  domain.BudgetRepository
	expenses domain.ExpenseRepository
	reports  domain.ReportRepository
	mu       sync.Mutex
}

func New(b domain.BudgetRepository, e domain.ExpenseRepository, r domain.ReportRepository) Service {
	return &application{budgets: b, expenses: e, reports: r}
}
func (s *application) SetBudget(b Budget) error {
	if err := b.Validate(); err != nil {
		return ValidationError{Err: err}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.budgets.SetBudget(b)
}
func (s *application) ListBudgets() ([]Budget, error)           { return s.budgets.ListBudgets() }
func (s *application) ListTransactions() ([]Transaction, error) { return s.expenses.ListTransactions() }
func (s *application) AddTransaction(tx Transaction) (Transaction, error) {
	if err := tx.Validate(); err != nil {
		return Transaction{}, ValidationError{Err: err}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := s.budgets.GetBudget(tx.Category)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return Transaction{}, err
	}
	if err == nil {
		spent, err := s.expenses.SumByCategory(tx.Category)
		if err != nil {
			return Transaction{}, err
		}
		if spent+tx.Amount > b.Limit {
			return Transaction{}, ErrBudgetExceeded
		}
	}
	return s.expenses.AddTransaction(tx)
}
func (s *application) GetReportSummary(ctx context.Context, from, to string) (ReportSummary, error) {
	if err := ValidateReportRange(from, to); err != nil {
		return ReportSummary{}, ValidationError{Err: err}
	}
	return s.reports.GetReportSummary(ctx, from, to)
}

// LoadBudgets reads a JSON array of budgets and stores them via SetBudget.
func (s *application) LoadBudgets(r io.Reader) error {
	if r == nil {
		return errors.New("budget reader is nil")
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return fmt.Errorf("read budgets: %w", err)
	}
	var items []Budget
	if err := json.Unmarshal(data, &items); err != nil {
		return fmt.Errorf("parse budgets JSON: %w", err)
	}
	for _, b := range items {
		if err := s.SetBudget(b); err != nil {
			return fmt.Errorf("budget %q: %w", b.Category, err)
		}
	}
	return nil
}

// ValidateReportRange checks date strings before querying.
func ValidateReportRange(from, to string) error {
	if from == "" || to == "" {
		return fmt.Errorf("from and to query parameters are required (YYYY-MM-DD)")
	}
	if _, err := time.Parse("2006-01-02", from); err != nil {
		return fmt.Errorf("invalid from date: use YYYY-MM-DD")
	}
	if _, err := time.Parse("2006-01-02", to); err != nil {
		return fmt.Errorf("invalid to date: use YYYY-MM-DD")
	}
	return nil
}
