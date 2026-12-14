package service

import (
	"context"
	"errors"
	"ledger/internal/domain"
	"testing"
)

type memory struct {
	budget  Budget
	missing bool
	spent   float64
	inserts int
	err     error
}

func (m *memory) SetBudget(ctx context.Context, b Budget) error { m.budget = b; return m.err }
func (m *memory) GetBudget(context.Context, string) (Budget, error) {
	if m.err != nil {
		return Budget{}, m.err
	}
	if m.missing {
		return Budget{}, domain.ErrNotFound
	}
	return m.budget, nil
}
func (m *memory) ListBudgets(ctx context.Context) ([]Budget, error)      { return []Budget{m.budget}, m.err }
func (m *memory) SumByCategory(context.Context, string) (float64, error) { return m.spent, m.err }
func (m *memory) AddTransaction(ctx context.Context, tx Transaction) (Transaction, error) {
	m.inserts++
	tx.ID = m.inserts
	return tx, m.err
}
func (m *memory) ListTransactions(ctx context.Context) ([]Transaction, error) { return nil, m.err }
func TestBudgetRule(t *testing.T) {
	for _, tc := range []struct {
		name          string
		amount, spent float64
		missing       bool
		want          error
		inserts       int
	}{
		{"within limit", 40, 50, false, nil, 1}, {"exact limit", 50, 50, false, nil, 1},
		{"over limit", 51, 50, false, ErrBudgetExceeded, 0}, {"without budget", 200, 0, true, nil, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &memory{budget: Budget{Category: "food", Limit: 100}, spent: tc.spent, missing: tc.missing}
			s := New(m, m, nil)
			_, err := s.AddTransaction(context.Background(), Transaction{Amount: tc.amount, Category: "food", Date: "2026-01-01"})
			if !errors.Is(err, tc.want) || m.inserts != tc.inserts {
				t.Fatalf("err=%v inserts=%d", err, m.inserts)
			}
		})
	}
}
func TestValidationAndRepositoryFailure(t *testing.T) {
	failure := errors.New("storage unavailable")
	m := &memory{err: failure}
	s := New(m, m, nil)
	_, err := s.AddTransaction(context.Background(), Transaction{Amount: 0, Category: "food", Date: "2026-01-01"})
	var validation ValidationError
	if !errors.As(err, &validation) || m.inserts != 0 {
		t.Fatalf("validation: %v", err)
	}
	_, err = s.AddTransaction(context.Background(), Transaction{Amount: 1, Category: "food", Date: "2026-01-01"})
	if !errors.Is(err, failure) || m.inserts != 0 {
		t.Fatalf("storage: %v", err)
	}
	if err = s.SetBudget(context.Background(), Budget{Category: "food", Limit: 0}); !errors.As(err, &validation) {
		t.Fatalf("budget validation: %v", err)
	}
}
