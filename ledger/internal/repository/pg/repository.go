package pg

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/redis/go-redis/v9"
	"ledger/internal/cache"
	"ledger/internal/domain"
)

type Transaction = domain.Transaction
type Budget = domain.Budget
type ReportSummary = domain.ReportSummary
type ReportCategoryRow = domain.ReportCategoryRow
type Repository struct {
	db    *sql.DB
	cache *redis.Client
}

func New(db *sql.DB, c *redis.Client) *Repository { return &Repository{db: db, cache: c} }

var _ domain.BudgetRepository = (*Repository)(nil)
var _ domain.ExpenseRepository = (*Repository)(nil)
var _ domain.ReportRepository = (*Repository)(nil)

const budgetsCacheKey = "budgets:all"

// Reset clears tables and cache. Intended for tests.
func (r *Repository) Reset() error {
	if r.db == nil {
		return nil
	}
	if _, err := r.db.Exec(`TRUNCATE TABLE expenses, budgets RESTART IDENTITY`); err != nil {
		return fmt.Errorf("truncate tables: %w", err)
	}
	if c := r.cache; c != nil {
		ctx := context.Background()
		_ = c.Del(ctx, budgetsCacheKey).Err()
		keys, _ := c.Keys(ctx, "report:summary:*").Result()
		if len(keys) > 0 {
			_ = c.Del(ctx, keys...).Err()
		}
	}
	return nil
}

// SetBudget adds or updates a budget for the given category.
func (r *Repository) SetBudget(b Budget) error {
	if r.db == nil {
		return errors.New("database not initialized")
	}

	_, err := r.db.Exec(`
		INSERT INTO budgets (category, limit_amount)
		VALUES ($1, $2)
		ON CONFLICT (category) DO UPDATE SET limit_amount = EXCLUDED.limit_amount`,
		b.Category, b.Limit)
	if err != nil {
		return fmt.Errorf("upsert budget: %w", err)
	}

	if c := r.cache; c != nil {
		_ = c.Del(context.Background(), budgetsCacheKey).Err()
	}
	return nil
}

// AddTransaction persists a transaction after validation and budget checks.
func (r *Repository) AddTransaction(tx Transaction) (Transaction, error) {
	err := r.db.QueryRow(`
		INSERT INTO expenses (amount, category, description, date)
		VALUES ($1, $2, $3, $4::date)
		RETURNING id`,
		tx.Amount, tx.Category, tx.Description, tx.Date,
	).Scan(&tx.ID)
	if err != nil {
		return Transaction{}, fmt.Errorf("insert expense: %w", err)
	}
	return tx, nil
}

// ListTransactions returns all expenses ordered by date and id descending.
func (r *Repository) ListTransactions() ([]Transaction, error) {
	if r.db == nil {
		return nil, errors.New("database not initialized")
	}
	rows, err := r.db.Query(`
		SELECT id, amount, category, description, date::text
		FROM expenses
		ORDER BY date DESC, id DESC`)
	if err != nil {
		return nil, fmt.Errorf("list expenses: %w", err)
	}
	defer rows.Close()

	var out []Transaction
	for rows.Next() {
		var tx Transaction
		if err := rows.Scan(&tx.ID, &tx.Amount, &tx.Category, &tx.Description, &tx.Date); err != nil {
			return nil, fmt.Errorf("scan expense: %w", err)
		}
		out = append(out, tx)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate expenses: %w", err)
	}
	if out == nil {
		out = []Transaction{}
	}
	return out, nil
}

// ListBudgets returns all budgets ordered by category.
func (r *Repository) ListBudgets() ([]Budget, error) {
	if r.db == nil {
		return nil, errors.New("database not initialized")
	}

	ctx := context.Background()
	if c := r.cache; c != nil {
		val, err := c.Get(ctx, budgetsCacheKey).Result()
		if err == nil {
			var cached []Budget
			if json.Unmarshal([]byte(val), &cached) == nil {
				return cached, nil
			}
		} else if err != redis.Nil {
			return nil, fmt.Errorf("redis get budgets: %w", err)
		}
	}

	rows, err := r.db.Query(`
		SELECT category, limit_amount
		FROM budgets
		ORDER BY category`)
	if err != nil {
		return nil, fmt.Errorf("list budgets: %w", err)
	}
	defer rows.Close()

	var out []Budget
	for rows.Next() {
		var b Budget
		if err := rows.Scan(&b.Category, &b.Limit); err != nil {
			return nil, fmt.Errorf("scan budget: %w", err)
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate budgets: %w", err)
	}
	if out == nil {
		out = []Budget{}
	}

	if c := r.cache; c != nil {
		if raw, err := json.Marshal(out); err == nil {
			_ = c.Set(ctx, budgetsCacheKey, raw, cache.BudgetsListTTL).Err()
		}
	}
	return out, nil
}

func (r *Repository) GetBudget(category string) (Budget, error) {
	var b Budget
	err := r.db.QueryRow(`SELECT category, limit_amount FROM budgets WHERE category = $1`, category).Scan(&b.Category, &b.Limit)
	if errors.Is(err, sql.ErrNoRows) {
		return b, domain.ErrNotFound
	}
	if err != nil {
		return b, fmt.Errorf("load budget: %w", err)
	}
	return b, nil
}
func (r *Repository) SumByCategory(category string) (float64, error) {
	var total float64
	err := r.db.QueryRow(`SELECT COALESCE(SUM(amount),0) FROM expenses WHERE category = $1`, category).Scan(&total)
	if err != nil {
		return 0, fmt.Errorf("sum expenses: %w", err)
	}
	return total, nil
}

// GetReportSummary returns aggregated expenses by category for [from, to] (YYYY-MM-DD).
// Results are cached in Redis for a short TTL.
func (r *Repository) GetReportSummary(ctx context.Context, from, to string) (ReportSummary, error) {
	if r.db == nil {
		return ReportSummary{}, fmt.Errorf("database not initialized")
	}

	key := fmt.Sprintf("report:summary:%s:%s", from, to)
	if c := r.cache; c != nil {
		val, err := c.Get(ctx, key).Result()
		if err == nil {
			var cached ReportSummary
			if json.Unmarshal([]byte(val), &cached) == nil {
				return cached, nil
			}
		} else if err != redis.Nil {
			return ReportSummary{}, fmt.Errorf("redis get: %w", err)
		}
	}

	summary, err := r.loadReportFromDB(from, to)
	if err != nil {
		return ReportSummary{}, err
	}

	if c := r.cache; c != nil {
		raw, err := json.Marshal(summary)
		if err == nil {
			_ = c.Set(ctx, key, raw, cache.ReportSummaryTTL).Err()
		}
	}

	return summary, nil
}

func (r *Repository) loadReportFromDB(from, to string) (ReportSummary, error) {
	rows, err := r.db.Query(`
		SELECT category, COALESCE(SUM(amount), 0)
		FROM expenses
		WHERE date >= $1::date AND date <= $2::date
		GROUP BY category
		ORDER BY category`,
		from, to)
	if err != nil {
		return ReportSummary{}, fmt.Errorf("query report: %w", err)
	}
	defer rows.Close()

	var summary ReportSummary
	summary.From = from
	summary.To = to

	for rows.Next() {
		var row ReportCategoryRow
		if err := rows.Scan(&row.Category, &row.Total); err != nil {
			return ReportSummary{}, fmt.Errorf("scan report row: %w", err)
		}
		summary.GrandTotal += row.Total
		summary.Categories = append(summary.Categories, row)
	}
	if err := rows.Err(); err != nil {
		return ReportSummary{}, fmt.Errorf("iterate report: %w", err)
	}
	if summary.Categories == nil {
		summary.Categories = []ReportCategoryRow{}
	}
	return summary, nil
}
