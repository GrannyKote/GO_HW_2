package app

import (
	"context"
	"fmt"
	"ledger/internal/cache"
	"ledger/internal/db"
	"ledger/internal/repository/pg"
	"ledger/internal/service"
)

// New builds one independent service. Migrations must be applied separately.
func New(ctx context.Context) (service.Service, func(), error) {
	conn, err := db.Open(ctx, db.DSNFromEnv())
	if err != nil {
		return nil, nil, fmt.Errorf("database: %w", err)
	}
	c, err := cache.Init(ctx)
	if err != nil {
		_ = conn.Close()
		return nil, nil, fmt.Errorf("redis: %w", err)
	}
	repo := pg.New(conn, c)
	closeFn := func() { _ = c.Close(); _ = conn.Close() }
	return service.New(repo, repo, repo), closeFn, nil
}
