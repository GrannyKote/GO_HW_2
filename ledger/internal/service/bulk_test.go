package service

import (
	"context"
	"errors"
	"fmt"
	"ledger/internal/domain"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type bulkRepository struct {
	mu           sync.Mutex
	budgets      map[string]Budget
	spent        map[string]float64
	stored       []Transaction
	beforeInsert func(context.Context, Transaction) error
}

func (r *bulkRepository) SetBudget(ctx context.Context, b Budget) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.budgets[b.Category] = b
	return ctx.Err()
}
func (r *bulkRepository) GetBudget(ctx context.Context, category string) (Budget, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	b, ok := r.budgets[category]
	if !ok {
		return b, domain.ErrNotFound
	}
	return b, ctx.Err()
}
func (r *bulkRepository) ListBudgets(context.Context) ([]Budget, error) { return nil, nil }
func (r *bulkRepository) SumByCategory(ctx context.Context, category string) (float64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.spent[category], ctx.Err()
}
func (r *bulkRepository) AddTransaction(ctx context.Context, tx Transaction) (Transaction, error) {
	if r.beforeInsert != nil {
		if err := r.beforeInsert(ctx, tx); err != nil {
			return Transaction{}, err
		}
	}
	if err := ctx.Err(); err != nil {
		return Transaction{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	tx.ID = len(r.stored) + 1
	r.stored = append(r.stored, tx)
	r.spent[tx.Category] += tx.Amount
	return tx, nil
}
func (r *bulkRepository) ListTransactions(context.Context) ([]Transaction, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Transaction(nil), r.stored...), nil
}
func newBulkService() (*application, *bulkRepository) {
	r := &bulkRepository{budgets: map[string]Budget{}, spent: map[string]float64{}}
	return New(r, r, nil).(*application), r
}

func TestBulkImportBudgetAndErrorIndexes(t *testing.T) {
	s, r := newBulkService()
	r.budgets["food"] = Budget{Category: "food", Limit: 100}
	items := make([]Transaction, 42)
	for i := range 40 {
		items[i] = Transaction{Amount: 10, Category: "food", Date: "2026-01-01"}
	}
	items[40] = Transaction{Amount: 0, Category: "food", Date: "2026-01-01"}
	items[41] = Transaction{Amount: 1, Date: "2026-01-01"}
	summary, err := s.BulkImport(context.Background(), items, 8)
	if err != nil || summary.Accepted != 10 || summary.Rejected != 32 || summary.Unprocessed != 0 || len(summary.Errors) != 32 {
		t.Fatalf("summary=%+v err=%v", summary, err)
	}
	if len(r.stored) != 10 || r.spent["food"] != 100 {
		t.Fatalf("stored=%d spent=%v", len(r.stored), r.spent)
	}
	previous := -1
	for _, failure := range summary.Errors {
		if failure.Index <= previous || failure.Index >= len(items) || failure.Error == "" {
			t.Fatalf("invalid failure: %+v", failure)
		}
		previous = failure.Index
	}
}

func TestBulkImportWorkerBoundAndParallelism(t *testing.T) {
	s, r := newBulkService()
	started := make(chan struct{}, 12)
	release := make(chan struct{})
	var active, peak atomic.Int32
	r.beforeInsert = func(ctx context.Context, _ Transaction) error {
		count := active.Add(1)
		defer active.Add(-1)
		for {
			old := peak.Load()
			if old >= count || peak.CompareAndSwap(old, count) {
				break
			}
		}
		started <- struct{}{}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-release:
			return nil
		}
	}
	// Distinct lock stripes ensure this test measures the pool, not category locks.
	seen := map[chan struct{}]bool{}
	items := []Transaction{}
	for i := 0; len(items) < 12; i++ {
		category := fmt.Sprint(i)
		gate := s.categoryGate(category)
		if !seen[gate] {
			seen[gate] = true
			items = append(items, Transaction{Amount: 1, Category: category, Date: "2026-01-01"})
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	done := make(chan ImportSummary, 1)
	go func() { summary, _ := s.BulkImport(ctx, items, 4); done <- summary }()
	for range 4 {
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("workers did not run concurrently")
		}
	}
	close(release)
	summary := <-done
	if peak.Load() != 4 || active.Load() != 0 || summary.Accepted != 12 {
		t.Fatalf("peak=%d active=%d summary=%+v", peak.Load(), active.Load(), summary)
	}
}

func TestBulkImportPartialCancellation(t *testing.T) {
	s, r := newBulkService()
	started := make(chan struct{})
	r.beforeInsert = func(ctx context.Context, tx Transaction) error {
		if tx.Description == "block" {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		}
		return nil
	}
	items := []Transaction{{Amount: 1, Category: "food", Date: "2026-01-01"}, {Amount: 1, Category: "food", Description: "block", Date: "2026-01-01"}, {Amount: 1, Category: "food", Date: "2026-01-01"}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type outcome struct {
		summary ImportSummary
		err     error
	}
	done := make(chan outcome, 1)
	go func() { summary, err := s.BulkImport(ctx, items, 1); done <- outcome{summary, err} }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("second item did not start")
	}
	cancel()
	select {
	case result := <-done:
		if !errors.Is(result.err, context.Canceled) || result.summary.Accepted != 1 || result.summary.Rejected != 1 || result.summary.Unprocessed != 1 || result.summary.Errors[0].Index != 1 {
			t.Fatalf("result=%+v", result)
		}
		if len(r.stored) != 1 {
			t.Fatalf("stored=%d", len(r.stored))
		}
	case <-time.After(time.Second):
		t.Fatal("pool or collector did not stop")
	}
}

func TestBulkImportInputsAndStorageFailure(t *testing.T) {
	s, r := newBulkService()
	for _, workers := range []int{0, -1, MaxImportWorkers + 1} {
		_, err := s.BulkImport(context.Background(), nil, workers)
		var validation ValidationError
		if !errors.As(err, &validation) {
			t.Fatalf("workers=%d err=%v", workers, err)
		}
	}
	summary, err := s.BulkImport(context.Background(), nil, 4)
	if err != nil || summary.Errors == nil || summary.Accepted != 0 || summary.Rejected != 0 || summary.Unprocessed != 0 {
		t.Fatalf("empty: %+v %v", summary, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	summary, err = s.BulkImport(ctx, []Transaction{{Amount: 1, Category: "food"}}, 4)
	if !errors.Is(err, context.Canceled) || summary.Unprocessed != 1 || summary.Rejected != 0 {
		t.Fatalf("canceled: %+v %v", summary, err)
	}
	r.beforeInsert = func(context.Context, Transaction) error { return errors.New("storage failed") }
	summary, err = s.BulkImport(context.Background(), []Transaction{{Amount: 1, Category: "food", Date: "2026-01-01"}}, 4)
	if err != nil || summary.Accepted != 0 || summary.Rejected != 1 || summary.Errors[0].Error != "storage failed" {
		t.Fatalf("storage: %+v %v", summary, err)
	}
}
