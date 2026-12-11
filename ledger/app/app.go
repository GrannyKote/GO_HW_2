// Package app is the public Ledger initialization boundary.
package app

import (
	"context"
	"ledger/internal/app"
	"ledger/service"
)

func New(ctx context.Context) (service.Service, func(), error) { return app.New(ctx) }
