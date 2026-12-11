package main

import (
	"context"
	"log"
	"net/http"

	"gateway/internal/api"
	"ledger/app"
)

func main() {
	ctx := context.Background()
	svc, closeFn, err := app.New(ctx)
	if err != nil {
		log.Fatalf("init ledger storage: %v", err)
	}
	defer closeFn()

	h := api.NewHandler(svc)
	addr := ":8080"
	log.Printf("Gateway listening on %s", addr)
	if err := http.ListenAndServe(addr, api.NewRouter(h)); err != nil {
		log.Fatal(err)
	}
}
