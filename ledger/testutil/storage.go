// Package testutil provides isolated lifecycle helpers for storage integration tests.
// Reset is destructive: use a dedicated test database and Redis database.
package testutil

import (
	"context"
	"ledger/internal/cache"
	"ledger/internal/db"
	"ledger/internal/repository/pg"
	"ledger/internal/service"
)

func New(ctx context.Context) (service.Service, func() error, func(), error) {
	conn, err := db.Open(ctx, db.DSNFromEnv())
	if err != nil {
		return nil, nil, nil, err
	}
	c, err := cache.Init(ctx)
	if err != nil {
		_ = conn.Close()
		return nil, nil, nil, err
	}
	repo := pg.New(conn, c)
	return service.New(repo, repo, repo), func() error { return repo.Reset(ctx) }, func() { _ = c.Close(); _ = conn.Close() }, nil
}

// NewPostgres creates an uncached service for tests that exercise SQL without Redis.
func NewPostgres(ctx context.Context) (service.Service, func() error, func(), error) {
	conn, err := db.Open(ctx, db.DSNFromEnv())
	if err != nil {
		return nil, nil, nil, err
	}
	repo := pg.New(conn, nil)
	return service.New(repo, repo, repo), func() error { return repo.Reset(ctx) }, func() { _ = conn.Close() }, nil
}
