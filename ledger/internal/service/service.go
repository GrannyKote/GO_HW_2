package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"ledger/internal/domain"
	"log"
	"math"
	"sort"
	"sync"
	"time"
)

type Transaction = domain.Transaction
type Budget = domain.Budget
type ReportSummary = domain.ReportSummary

var ErrBudgetExceeded = domain.ErrBudgetExceeded

type ValidationError = domain.ValidationError
type Service interface {
	SetBudget(context.Context, Budget) error
	ListBudgets(context.Context) ([]Budget, error)
	AddTransaction(context.Context, Transaction) (Transaction, error)
	ListTransactions(context.Context) ([]Transaction, error)
	GetReportSummary(context.Context, string, string) (ReportSummary, error)
	LoadBudgets(context.Context, io.Reader) error
	BulkImport(context.Context, []Transaction, int) (ImportSummary, error)
}
type application struct {
	budgets  domain.BudgetRepository
	expenses domain.ExpenseRepository
	reports  domain.ReportRepository
	gates    [64]chan struct{}
}

func New(b domain.BudgetRepository, e domain.ExpenseRepository, r domain.ReportRepository) Service {
	s := &application{budgets: b, expenses: e, reports: r}
	for i := range s.gates {
		s.gates[i] = make(chan struct{}, 1)
	}
	return s
}
func (s *application) SetBudget(ctx context.Context, b Budget) error {
	if err := b.Validate(); err != nil {
		return ValidationError{Err: err}
	}
	if err := s.acquire(ctx, b.Category); err != nil {
		return err
	}
	defer s.release(b.Category)
	return s.budgets.SetBudget(ctx, b)
}
func (s *application) ListBudgets(ctx context.Context) ([]Budget, error) {
	return s.budgets.ListBudgets(ctx)
}
func (s *application) ListTransactions(ctx context.Context) ([]Transaction, error) {
	return s.expenses.ListTransactions(ctx)
}
func (s *application) AddTransaction(ctx context.Context, tx Transaction) (Transaction, error) {
	if err := tx.Validate(); err != nil {
		return Transaction{}, ValidationError{Err: err}
	}
	if err := s.acquire(ctx, tx.Category); err != nil {
		return Transaction{}, err
	}
	defer s.release(tx.Category)
	// PostgreSQL implements the whole check-and-insert transaction, across processes.
	if atomic, ok := s.expenses.(interface {
		AddWithinBudget(context.Context, Transaction) (Transaction, error)
	}); ok {
		return atomic.AddWithinBudget(ctx, tx)
	}
	b, err := s.budgets.GetBudget(ctx, tx.Category)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return Transaction{}, err
	}
	if err == nil {
		spent, err := s.expenses.SumByCategory(ctx, tx.Category)
		if err != nil {
			return Transaction{}, err
		}
		if int64(math.Round(spent*100))+int64(math.Round(tx.Amount*100)) > int64(math.Round(b.Limit*100)) {
			return Transaction{}, ErrBudgetExceeded
		}
	}
	return s.expenses.AddTransaction(ctx, tx)
}

// categoryGate selects one of a bounded set of locks. Hash collisions only
// serialize unrelated categories; budget checks for the same category stay atomic.
func (s *application) categoryGate(category string) chan struct{} {
	return s.gates[crc32.ChecksumIEEE([]byte(category))%uint32(len(s.gates))]
}

// acquire allows a waiting request to cancel instead of blocking on a mutex.
func (s *application) acquire(ctx context.Context, category string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case s.categoryGate(category) <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (s *application) release(category string) { <-s.categoryGate(category) }

// GetReportSummary runs independent category queries concurrently. Each worker
// owns one result slot; aggregation starts only after Wait, so no map is shared.
func (s *application) GetReportSummary(ctx context.Context, from, to string) (ReportSummary, error) {
	if err := ValidateReportRange(from, to); err != nil {
		return ReportSummary{}, ValidationError{Err: err}
	}
	if cached, ok := s.reports.(interface {
		CachedReport(context.Context, string, string, func() (ReportSummary, error)) (ReportSummary, error)
	}); ok {
		return cached.CachedReport(ctx, from, to, func() (ReportSummary, error) { return s.calculateReport(ctx, from, to) })
	}
	return s.calculateReport(ctx, from, to)
}

func (s *application) calculateReport(ctx context.Context, from, to string) (ReportSummary, error) {
	start, _ := time.Parse("2006-01-02", from)
	end, _ := time.Parse("2006-01-02", to)
	if err := ctx.Err(); err != nil {
		return ReportSummary{}, err
	}
	workCtx, cancel := context.WithCancel(ctx)
	heartbeatDone := make(chan struct{})
	go reportHeartbeat(workCtx, heartbeatDone)
	defer func() {
		cancel()
		<-heartbeatDone
		if err := ctx.Err(); err != nil {
			log.Printf("report: calculation canceled: %v", err)
		}
	}()
	categories, err := s.reports.ListCategories(workCtx, start, end)
	if err != nil {
		return ReportSummary{}, err
	}
	limits := map[string]float64{}
	if s.budgets != nil {
		budgets, err := s.budgets.ListBudgets(workCtx)
		if err != nil {
			return ReportSummary{}, err
		}
		known := map[string]bool{}
		for _, category := range categories {
			known[category] = true
		}
		for _, b := range budgets {
			limits[b.Category] = b.Limit
			if !known[b.Category] {
				categories = append(categories, b.Category)
				known[b.Category] = true
			}
		}
		sort.Strings(categories)
	}
	type result struct {
		total float64
		err   error
	}
	results := make([]result, len(categories))
	var workers sync.WaitGroup
	for i, category := range categories {
		workers.Add(1)
		go func(i int, category string) {
			defer workers.Done()
			if err := workCtx.Err(); err != nil {
				results[i].err = err
				return
			}
			results[i].total, results[i].err = s.reports.SumForPeriod(workCtx, category, start, end)
			if results[i].err != nil {
				cancel()
			}
		}(i, category)
	}
	workers.Wait()
	if err := ctx.Err(); err != nil {
		return ReportSummary{}, err
	}
	// Prefer the original storage error to sibling cancellation errors.
	for _, r := range results {
		if r.err != nil && !errors.Is(r.err, context.Canceled) {
			return ReportSummary{}, r.err
		}
	}
	for _, r := range results {
		if r.err != nil {
			return ReportSummary{}, r.err
		}
	}
	summary := ReportSummary{From: from, To: to, Categories: make([]domain.ReportCategoryRow, 0, len(categories))}
	var grandCents int64
	for i, category := range categories {
		row := domain.ReportCategoryRow{Category: category, Total: results[i].total, Budget: limits[category]}
		if row.Budget > 0 {
			row.BudgetPercent = math.Round(row.Total/row.Budget*10000) / 100
		}
		summary.Categories = append(summary.Categories, row)
		grandCents += int64(math.Round(results[i].total * 100))
	}
	summary.GrandTotal = float64(grandCents) / 100
	return summary, nil
}
func reportHeartbeat(ctx context.Context, done chan<- struct{}) {
	ticker := time.NewTicker(400 * time.Millisecond)
	defer close(done)
	defer ticker.Stop()
	defer log.Print("report: heartbeat stopped")
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			log.Print("report: calculating summary")
		}
	}
}

// LoadBudgets reads a JSON array of budgets and stores them via SetBudget.
func (s *application) LoadBudgets(ctx context.Context, r io.Reader) error {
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
		if err := s.SetBudget(ctx, b); err != nil {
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
	if parsed, err := time.Parse("2006-01-02", from); err != nil || parsed.Year() < 1 {
		return fmt.Errorf("invalid from date: use YYYY-MM-DD")
	}
	if parsed, err := time.Parse("2006-01-02", to); err != nil || parsed.Year() < 1 {
		return fmt.Errorf("invalid to date: use YYYY-MM-DD")
	}
	start, _ := time.Parse("2006-01-02", from)
	end, _ := time.Parse("2006-01-02", to)
	if start.After(end) {
		return fmt.Errorf("from must not be after to")
	}
	return nil
}
