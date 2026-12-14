-- +goose Up
CREATE TABLE users (
    id BIGSERIAL PRIMARY KEY,
    email TEXT UNIQUE NOT NULL,
    password_hash TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- User 0 is an isolated legacy partition. It is never accessible through JWT.
ALTER TABLE budgets ADD COLUMN user_id BIGINT NOT NULL DEFAULT 0;
ALTER TABLE expenses ADD COLUMN user_id BIGINT NOT NULL DEFAULT 0;
ALTER TABLE budgets DROP CONSTRAINT budgets_category_key;
ALTER TABLE budgets ADD CONSTRAINT budgets_user_category_key UNIQUE (user_id, category);
ALTER TABLE expenses DROP CONSTRAINT expenses_amount_check;
ALTER TABLE expenses ADD CONSTRAINT expenses_amount_check CHECK (amount > 0);
CREATE INDEX idx_expenses_user_category_date ON expenses(user_id, category, date);
CREATE TABLE ledger_versions (user_id BIGINT PRIMARY KEY, version BIGINT NOT NULL DEFAULT 0);

-- +goose Down
-- Restoring a global unique category is unsafe when several users share categories.
-- Down therefore aborts rather than deleting or combining users' financial records.
ALTER TABLE budgets ADD CONSTRAINT budgets_category_key UNIQUE (category);
DROP TABLE ledger_versions;
DROP INDEX idx_expenses_user_category_date;
ALTER TABLE budgets DROP CONSTRAINT budgets_user_category_key;
ALTER TABLE budgets DROP COLUMN user_id;
ALTER TABLE expenses DROP COLUMN user_id;
DROP TABLE users;
