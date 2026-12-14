package main

import (
	"context"
	"github.com/pressly/goose/v3"
	"ledger/internal/db"
	"ledger/migrations"
	"log"
	"time"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	conn, err := db.Open(ctx, db.DSNFromEnv())
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, conn, migrations.Files)
	if err != nil {
		log.Fatal(err)
	}
	results, err := provider.Up(ctx)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("migrations applied: %d", len(results))
}
