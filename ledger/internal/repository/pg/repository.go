package pg

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"finance/shared/security"
	"fmt"
	"github.com/redis/go-redis/v9"
	"ledger/internal/cache"
	"ledger/internal/domain"
	"log"
	"os"
	"time"
)

type Transaction = domain.Transaction
type Budget = domain.Budget
type Repository struct {
	db        *sql.DB
	cache     *redis.Client
	reportTTL time.Duration
}

func New(db *sql.DB, c *redis.Client) *Repository {
	ttl := 30 * time.Second
	if value := os.Getenv("REPORT_CACHE_TTL"); value != "" {
		if parsed, err := time.ParseDuration(value); err == nil && parsed > 0 {
			ttl = parsed
		}
	}
	return &Repository{db: db, cache: c, reportTTL: ttl}
}

var _ domain.BudgetRepository = (*Repository)(nil)
var _ domain.ExpenseRepository = (*Repository)(nil)
var _ domain.ReportRepository = (*Repository)(nil)

// Reset is destructive and belongs only to isolated integration-test databases.
func (r *Repository) Reset(ctx context.Context) error {
	_, err := r.db.ExecContext(ctx, `TRUNCATE expenses,budgets,ledger_versions RESTART IDENTITY`)
	if err == nil && r.cache != nil {
		_, err = r.db.ExecContext(ctx, `INSERT INTO ledger_versions(user_id,version) VALUES(0,$1)`, time.Now().UnixNano())
	}
	return err
}

// All writers take the same transaction-scoped lock, including missing budgets.
func lockCategory(ctx context.Context, tx *sql.Tx, user int64, category string) error {
	_, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, fmt.Sprintf("%d:%s", user, category))
	return err
}
func bump(ctx context.Context, tx *sql.Tx, user int64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO ledger_versions(user_id,version) VALUES($1,1) ON CONFLICT(user_id) DO UPDATE SET version=ledger_versions.version+1`, user)
	return err
}
func (r *Repository) SetBudget(ctx context.Context, b Budget) error {
	user := security.UserID(ctx)
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = lockCategory(ctx, tx, user, b.Category); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO budgets(user_id,category,limit_amount) VALUES($1,$2,$3) ON CONFLICT(user_id,category) DO UPDATE SET limit_amount=EXCLUDED.limit_amount`, user, b.Category, b.Limit)
	if err != nil {
		return err
	}
	if err = bump(ctx, tx, user); err != nil {
		return err
	}
	return tx.Commit()
}
func (r *Repository) AddTransaction(ctx context.Context, item Transaction) (Transaction, error) {
	return r.AddWithinBudget(ctx, item)
}
func (r *Repository) AddWithinBudget(ctx context.Context, item Transaction) (Transaction, error) {
	user := security.UserID(ctx)
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Transaction{}, err
	}
	defer tx.Rollback()
	if err = lockCategory(ctx, tx, user, item.Category); err != nil {
		return Transaction{}, err
	}
	var exceeded bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM budgets b WHERE b.user_id=$1 AND b.category=$2 AND (SELECT COALESCE(SUM(amount),0) FROM expenses WHERE user_id=$1 AND category=$2)+$3::numeric > b.limit_amount)`, user, item.Category, item.Amount).Scan(&exceeded)
	if err != nil {
		return Transaction{}, err
	}
	if exceeded {
		return Transaction{}, domain.ErrBudgetExceeded
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO expenses(user_id,amount,category,description,date) VALUES($1,$2,$3,$4,$5::date) RETURNING id`, user, item.Amount, item.Category, item.Description, item.Date).Scan(&item.ID)
	if err != nil {
		return Transaction{}, err
	}
	if err = bump(ctx, tx, user); err != nil {
		return Transaction{}, err
	}
	if err = tx.Commit(); err != nil {
		return Transaction{}, err
	}
	return item, nil
}
func (r *Repository) ListTransactions(ctx context.Context) ([]Transaction, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id,amount,category,COALESCE(description,''),date::text FROM expenses WHERE user_id=$1 ORDER BY date DESC,id DESC`, security.UserID(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Transaction{}
	for rows.Next() {
		var item Transaction
		if err = rows.Scan(&item.ID, &item.Amount, &item.Category, &item.Description, &item.Date); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
func (r *Repository) ListBudgets(ctx context.Context) ([]Budget, error) {

	user := security.UserID(ctx)
	key := ""
	if r.cache != nil {
		version, err := r.dataVersion(ctx)
		if err != nil {
			return nil, err
		}
		key = fmt.Sprintf("budgets:all:%d:%d", user, version)
		raw, err := r.cache.Get(ctx, key).Bytes()
		if err == nil {
			var budgets []Budget
			if json.Unmarshal(raw, &budgets) == nil && budgets != nil {
				log.Printf("budgets cache hit user=%d key=%s", user, key)
				return budgets, nil
			}
		} else if !errors.Is(err, redis.Nil) {
			log.Printf("budgets cache unavailable: %v", err)
		}
		log.Printf("budgets cache miss user=%d key=%s", user, key)
	}
	rows, err := r.db.QueryContext(ctx, `SELECT category,limit_amount FROM budgets WHERE user_id=$1 ORDER BY category`, security.UserID(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Budget{}
	for rows.Next() {
		var b Budget
		if err = rows.Scan(&b.Category, &b.Limit); err != nil {
			return nil, err
		}
		out = append(out, b)
	}

	if err = rows.Err(); err != nil {
		return nil, err
	}
	if r.cache != nil {
		if raw, err := json.Marshal(out); err == nil {
			if err = r.cache.Set(ctx, key, raw, cache.BudgetsListTTL).Err(); err != nil {
				log.Printf("budgets cache write: %v", err)
			} else {
				log.Printf("budgets cache set user=%d key=%s ttl=%s", user, key, cache.BudgetsListTTL)
			}
		}
	}
	return out, nil
}
func (r *Repository) GetBudget(ctx context.Context, category string) (Budget, error) {
	var b Budget
	err := r.db.QueryRowContext(ctx, `SELECT category,limit_amount FROM budgets WHERE user_id=$1 AND category=$2`, security.UserID(ctx), category).Scan(&b.Category, &b.Limit)
	if errors.Is(err, sql.ErrNoRows) {
		return b, domain.ErrNotFound
	}
	return b, err
}
func (r *Repository) SumByCategory(ctx context.Context, category string) (float64, error) {
	var total float64
	err := r.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount),0) FROM expenses WHERE user_id=$1 AND category=$2`, security.UserID(ctx), category).Scan(&total)
	return total, err
}
func (r *Repository) ListCategories(ctx context.Context, from, to time.Time) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT DISTINCT category FROM expenses WHERE user_id=$1 AND date BETWEEN $2::date AND $3::date ORDER BY category`, security.UserID(ctx), from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var s string
		if err = rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
func (r *Repository) SumForPeriod(ctx context.Context, category string, from, to time.Time) (float64, error) {
	var total float64
	err := r.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount),0) FROM expenses WHERE user_id=$1 AND category=$2 AND date BETWEEN $3::date AND $4::date`, security.UserID(ctx), category, from, to).Scan(&total)
	return total, err
}

// Committed mutations advance the DB version atomically with financial data.
// A stale in-flight computation can populate only its old version key.
func (r *Repository) CachedReport(ctx context.Context, from, to string, compute func() (domain.ReportSummary, error)) (domain.ReportSummary, error) {
	if r.cache == nil {
		return compute()
	}
	user := security.UserID(ctx)
	version, err := r.dataVersion(ctx)
	if err != nil {
		return domain.ReportSummary{}, err
	}
	key := fmt.Sprintf("report:summary:%d:%d:%s:%s", user, version, from, to)
	raw, err := r.cache.Get(ctx, key).Bytes()
	if err == nil {
		var report domain.ReportSummary
		if json.Unmarshal(raw, &report) == nil {
			log.Printf("report cache hit user=%d period=%s:%s", user, from, to)
			return report, nil
		}
	}
	if err != nil && !errors.Is(err, redis.Nil) {
		log.Printf("report cache unavailable: %v", err)
	}
	log.Printf("report cache miss user=%d period=%s:%s", user, from, to)
	report, err := compute()
	if err != nil {
		return report, err
	}
	if raw, err = json.Marshal(report); err == nil {
		if err = r.cache.Set(ctx, key, raw, r.reportTTL).Err(); err != nil {
			log.Printf("report cache write: %v", err)
		} else {
			log.Printf("report cache set user=%d key=%s ttl=%s", user, key, r.reportTTL)
		}
	}
	return report, nil
}

func (r *Repository) dataVersion(ctx context.Context) (int64, error) {
	var version int64
	err := r.db.QueryRowContext(ctx, `SELECT COALESCE((SELECT version FROM ledger_versions WHERE user_id=$1),0)`, security.UserID(ctx)).Scan(&version)
	return version, err
}
