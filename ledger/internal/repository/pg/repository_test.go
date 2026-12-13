package pg_test

import (
	"context"
	"errors"
	"ledger/internal/db"
	"ledger/internal/domain"
	"ledger/internal/repository/pg"
	"ledger/internal/service"
	"os"
	"testing"
	"time"
)

func TestPostgresReportAndCancellation(t *testing.T) {
	if os.Getenv("LEDGER_TEST_POSTGRES_ONLY") != "1" {
		t.Skip("requires a dedicated migrated test database and LEDGER_TEST_POSTGRES_ONLY=1")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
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
	for _, tx := range []domain.Transaction{
		{Amount: 12.5, Category: "food", Date: "2026-01-01"},
		{Amount: 7.5, Category: "food", Date: "2026-01-31"},
		{Amount: 30, Category: "transport", Date: "2026-01-15"},
		{Amount: 999, Category: "food", Date: "2025-12-31"},
	} {
		if _, err = repo.AddTransaction(ctx, tx); err != nil {
			t.Fatal(err)
		}
	}
	svc := service.New(repo, repo, repo)
	report, err := svc.GetReportSummary(ctx, "2026-01-01", "2026-01-31")
	if err != nil || report.GrandTotal != 50 || len(report.Categories) != 2 || report.Categories[0].Total != 20 {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	// An exclusive lock makes SELECT wait in PostgreSQL until its context cancels.
	lock, err := conn.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback()
	if _, err = lock.ExecContext(ctx, "LOCK TABLE expenses IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	short, stop := context.WithTimeout(ctx, 50*time.Millisecond)
	defer stop()
	_, err = svc.GetReportSummary(short, "2026-01-01", "2026-01-31")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected SQL deadline, got %v", err)
	}
	if err = lock.Rollback(); err != nil {
		t.Fatal(err)
	}
	// A new query must work after cancellation: no lingering workers or locked pool.
	_, err = svc.GetReportSummary(ctx, "2026-01-01", "2026-01-31")
	if err != nil {
		t.Fatalf("query after cancellation: %v", err)
	}
}
