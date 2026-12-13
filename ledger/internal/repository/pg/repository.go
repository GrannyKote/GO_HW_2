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
	"time"
)

type Transaction = domain.Transaction
type Budget = domain.Budget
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
func (r *Repository) Reset(ctx context.Context) error {
	if r.db == nil {
		return nil
	}
	if _, err := r.db.ExecContext(ctx, `TRUNCATE TABLE expenses, budgets RESTART IDENTITY`); err != nil {
		return fmt.Errorf("truncate tables: %w", err)
	}
	if c := r.cache; c != nil {
		_ = c.Del(ctx, budgetsCacheKey).Err()
		keys, _ := c.Keys(ctx, "report:summary:*").Result()
		if len(keys) > 0 {
			_ = c.Del(ctx, keys...).Err()
		}
	}
	return nil
}

// SetBudget adds or updates a budget for the given category.
func (r *Repository) SetBudget(ctx context.Context, b Budget) error {
	if r.db == nil {
		return errors.New("database not initialized")
	}

	_, err := r.db.ExecContext(ctx, `
		INSERT INTO budgets (category, limit_amount)
		VALUES ($1, $2)
		ON CONFLICT (category) DO UPDATE SET limit_amount = EXCLUDED.limit_amount`,
		b.Category, b.Limit)
	if err != nil {
		return fmt.Errorf("upsert budget: %w", err)
	}

	if c := r.cache; c != nil {
		_ = c.Del(ctx, budgetsCacheKey).Err()
	}
	return nil
}

// AddTransaction inserts a transaction; validation and budget rules belong to the service.
func (r *Repository) AddTransaction(ctx context.Context, tx Transaction) (Transaction, error) {
	err := r.db.QueryRowContext(ctx, `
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
func (r *Repository) ListTransactions(ctx context.Context) ([]Transaction, error) {
	if r.db == nil {
		return nil, errors.New("database not initialized")
	}
	rows, err := r.db.QueryContext(ctx, `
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
func (r *Repository) ListBudgets(ctx context.Context) ([]Budget, error) {
	if r.db == nil {
		return nil, errors.New("database not initialized")
	}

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

	rows, err := r.db.QueryContext(ctx, `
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

func (r *Repository) GetBudget(ctx context.Context, category string) (Budget, error) {
	var b Budget
	err := r.db.QueryRowContext(ctx, `SELECT category, limit_amount FROM budgets WHERE category = $1`, category).Scan(&b.Category, &b.Limit)
	if errors.Is(err, sql.ErrNoRows) {
		return b, domain.ErrNotFound
	}
	if err != nil {
		return b, fmt.Errorf("load budget: %w", err)
	}
	return b, nil
}
func (r *Repository) SumByCategory(ctx context.Context, category string) (float64, error) {
	var total float64
	err := r.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount),0) FROM expenses WHERE category = $1`, category).Scan(&total)
	if err != nil {
		return 0, fmt.Errorf("sum expenses: %w", err)
	}
	return total, nil
}

// ListCategories returns categories with expenses in the inclusive date range.
func (r *Repository) ListCategories(ctx context.Context, from, to time.Time) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT DISTINCT category FROM expenses WHERE date >= $1::date AND date <= $2::date ORDER BY category`, from, to)
	if err != nil {
		return nil, fmt.Errorf("list report categories: %w", err)
	}
	defer rows.Close()
	categories := []string{}
	for rows.Next() {
		var category string
		if err := rows.Scan(&category); err != nil {
			return nil, fmt.Errorf("scan category: %w", err)
		}
		categories = append(categories, category)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate categories: %w", err)
	}
	return categories, nil
}
func (r *Repository) SumForPeriod(ctx context.Context, category string, from, to time.Time) (float64, error) {
	var total float64
	err := r.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount),0) FROM expenses WHERE category=$1 AND date >= $2::date AND date <= $3::date`, category, from, to).Scan(&total)
	if err != nil {
		return 0, fmt.Errorf("sum category for report: %w", err)
	}
	return total, nil
}
