package pg_test

import (
	"context"
	"finance/shared/security"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"ledger/internal/db"
	"ledger/internal/domain"
	"ledger/internal/repository/pg"
	"ledger/internal/service"
	"os"
	"strings"
	"testing"
	"time"
)

func TestPostgresReportCacheTTLAndInvalidation(t *testing.T) {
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
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer client.Close()
	repo := pg.New(conn, client)
	if err = repo.Reset(ctx); err != nil {
		t.Fatal(err)
	}
	defer repo.Reset(ctx)
	user := security.WithUser(ctx, 77)
	other := security.WithUser(ctx, 78)
	svc := service.New(repo, repo, repo)
	from, to := "2026-01-01", "2026-01-31"
	_, err = svc.AddTransaction(user, domain.Transaction{Amount: 0.29, Category: "food", Date: from})
	if err != nil {
		t.Fatal(err)
	}
	first, err := svc.GetReportSummary(user, from, to)
	if err != nil || first.GrandTotal != 0.29 {
		t.Fatal(first, err)
	}
	keys := []string{}
	for _, key := range server.Keys() {
		if strings.HasPrefix(key, "report:summary:") {
			keys = append(keys, key)
		}
	}
	if len(keys) != 1 || server.TTL(keys[0]) <= 0 {
		t.Fatal("cache entry with TTL missing", keys)
	}
	server.Set(keys[0], `{"from":"2026-01-01","to":"2026-01-31","categories":[],"grand_total":99}`)
	server.SetTTL(keys[0], time.Minute)
	cached, err := svc.GetReportSummary(user, from, to)
	if err != nil || cached.GrandTotal != 99 {
		t.Fatal("cache miss instead of hit", cached, err)
	}
	isolated, err := svc.GetReportSummary(other, from, to)
	if err != nil || isolated.GrandTotal != 0 {
		t.Fatal("cache user isolation", isolated, err)
	}
	server.FastForward(2 * time.Minute)
	expired, err := svc.GetReportSummary(user, from, to)
	if err != nil || expired.GrandTotal != 0.29 {
		t.Fatal("TTL expiry", expired, err)
	}
	if err = svc.SetBudget(user, domain.Budget{Category: "food", Limit: 1}); err != nil {
		t.Fatal(err)
	}
	afterBudget, err := svc.GetReportSummary(user, from, to)
	if err != nil || afterBudget.Categories[0].BudgetPercent != 29 {
		t.Fatal("budget cache invalidation", afterBudget, err)
	}
	_, err = svc.AddTransaction(user, domain.Transaction{Amount: 0.01, Category: "food", Date: from})
	if err != nil {
		t.Fatal(err)
	}
	afterExpense, err := svc.GetReportSummary(user, from, to)
	if err != nil || afterExpense.GrandTotal != 0.30 {
		t.Fatal("expense cache invalidation", afterExpense, err)
	}
	server.SetError("ERR cache unavailable") // Redis failures must not prevent reports from using PostgreSQL.
	fallback, err := svc.GetReportSummary(user, from, to)
	if err != nil || fallback.GrandTotal != 0.30 {
		t.Fatal("cache failure fallback", fallback, err)
	}
}
