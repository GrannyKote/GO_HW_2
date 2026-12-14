package pg_test

import (
	"context"
	"errors"
	"finance/shared/security"
	"ledger/internal/db"
	"ledger/internal/domain"
	"ledger/internal/repository/pg"
	"ledger/internal/service"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPostgresAtomicBudgetAndIsolation(t *testing.T) {
	if os.Getenv("LEDGER_TEST_POSTGRES_ONLY") != "1" {
		t.Skip("requires isolated migrated database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	conn, err := db.Open(ctx, db.DSNFromEnv())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	repo := pg.New(conn, nil)
	if err = repo.Reset(ctx); err != nil {
		t.Fatal(err)
	}
	defer repo.Reset(ctx)
	// Independent service instances have independent local locks, as separate processes do.
	services := []service.Service{service.New(repo, repo, repo), service.New(pg.New(conn, nil), pg.New(conn, nil), pg.New(conn, nil))}
	a := security.WithUser(ctx, 101)
	b := security.WithUser(ctx, 102)
	if err = services[0].SetBudget(a, domain.Budget{Category: "food", Limit: 0.30}); err != nil {
		t.Fatal(err)
	}
	var accepted atomic.Int32
	var group sync.WaitGroup
	for i := range 20 {
		group.Add(1)
		go func(i int) {
			defer group.Done()
			_, err := services[i%2].AddTransaction(a, domain.Transaction{Amount: 0.10, Category: "food", Date: "2026-01-01"})
			if err == nil {
				accepted.Add(1)
			} else if !errors.Is(err, domain.ErrBudgetExceeded) {
				t.Errorf("insert: %v", err)
			}
		}(i)
	}
	group.Wait()
	if accepted.Load() != 3 {
		t.Fatalf("accepted=%d, want 3", accepted.Load())
	}
	if _, err = services[0].AddTransaction(b, domain.Transaction{Amount: 1, Category: "food", Date: "2026-01-01"}); err != nil {
		t.Fatal(err)
	}
	items, err := services[0].ListTransactions(b)
	if err != nil || len(items) != 1 || items[0].Amount != 1 {
		t.Fatalf("other user: %+v %v", items, err)
	}
	budgets, err := services[0].ListBudgets(b)
	if err != nil || len(budgets) != 0 {
		t.Fatal("budget isolation", budgets, err)
	}
	report, err := services[0].GetReportSummary(a, "2026-01-01", "2026-01-31")
	if err != nil || report.GrandTotal != 0.30 || len(report.Categories) != 1 || report.Categories[0].BudgetPercent != 100 {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	if err = services[0].SetBudget(a, domain.Budget{Category: "unused", Limit: 10}); err != nil {
		t.Fatal(err)
	}
	report, err = services[0].GetReportSummary(a, "2026-01-01", "2026-01-31")
	if err != nil || len(report.Categories) != 2 || report.Categories[1].Total != 0 {
		t.Fatalf("unused budget missing: %+v %v", report, err)
	}
}
