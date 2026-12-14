package pg_test

import (
	"context"
	"finance/shared/security"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"ledger/internal/cache"
	"ledger/internal/db"
	"ledger/internal/domain"
	"ledger/internal/repository/pg"
	"os"
	"strings"
	"testing"
	"time"
)

func TestBudgetsCacheHitTTLIsolationAndInvalidation(t *testing.T) {
	if os.Getenv("LEDGER_TEST_POSTGRES_ONLY") != "1" {
		t.Skip("requires isolated migrated database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := db.Open(ctx, db.DSNFromEnv())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr(), MaxRetries: -1})
	defer client.Close()
	repo := pg.New(conn, client)
	if err = repo.Reset(ctx); err != nil {
		t.Fatal(err)
	}
	defer repo.Reset(ctx)
	a, b := security.WithUser(ctx, 501), security.WithUser(ctx, 502)
	if err = repo.SetBudget(a, domain.Budget{Category: "food", Limit: 100}); err != nil {
		t.Fatal(err)
	}
	items, err := repo.ListBudgets(a)
	if err != nil || len(items) != 1 || items[0].Limit != 100 {
		t.Fatal(items, err)
	}
	keys := server.Keys()
	if len(keys) != 1 || !strings.HasPrefix(keys[0], "budgets:all:501:") || server.TTL(keys[0]) != cache.BudgetsListTTL {
		t.Fatal("cache entry/TTL", keys)
	}
	key := keys[0]
	server.Set(key, `[{"Category":"food","Limit":99}]`)
	server.SetTTL(key, cache.BudgetsListTTL)
	items, err = repo.ListBudgets(a)
	if err != nil || items[0].Limit != 99 {
		t.Fatal("cache hit", items, err)
	}
	other, err := repo.ListBudgets(b)
	if err != nil || len(other) != 0 {
		t.Fatal("user cache isolation", other, err)
	}
	server.FastForward(cache.BudgetsListTTL + time.Second)
	items, err = repo.ListBudgets(a)
	if err != nil || items[0].Limit != 100 {
		t.Fatal("TTL expiration", items, err)
	}
	if err = repo.SetBudget(a, domain.Budget{Category: "food", Limit: 200}); err != nil {
		t.Fatal(err)
	}
	items, err = repo.ListBudgets(a)
	if err != nil || items[0].Limit != 200 {
		t.Fatal("SetBudget invalidation", items, err)
	}
	// An old in-flight read cannot poison the new revision's key.
	server.Set(key, `[{"Category":"food","Limit":1}]`)
	items, err = repo.ListBudgets(a)
	if err != nil || items[0].Limit != 200 {
		t.Fatal("stale revision", items, err)
	}
	for _, key := range server.Keys() {
		if strings.HasPrefix(key, "budgets:all:501:") {
			server.Set(key, "invalid-json")
		}
	}
	items, err = repo.ListBudgets(a)
	if err != nil || items[0].Limit != 200 {
		t.Fatal("malformed cache fallback", items, err)
	}
	server.SetError("ERR unavailable")
	items, err = repo.ListBudgets(a)
	if err != nil || items[0].Limit != 200 {
		t.Fatal("Redis failure fallback", items, err)
	}
}
