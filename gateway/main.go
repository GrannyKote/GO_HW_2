package main

import (
	"context"
	"gateway/internal/api"
	"gateway/internal/ledgerclient"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

func main() {
	timeout, err := api.RequestTimeoutFromEnv()
	if err != nil {
		log.Fatal(err)
	}
	address := os.Getenv("LEDGER_ADDR")
	if address == "" {
		address = "localhost:50051"
	}
	startupTimeout := 5 * time.Second
	if value := os.Getenv("LEDGER_CONNECT_TIMEOUT"); value != "" {
		startupTimeout, err = time.ParseDuration(value)
		if err != nil || startupTimeout <= 0 {
			log.Fatal("LEDGER_CONNECT_TIMEOUT must be a positive duration")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), startupTimeout)
	svc, closeFn, err := ledgerclient.New(ctx, address)
	cancel()
	if err != nil {
		log.Fatalf("connect to Ledger %s: %v", address, err)
	}
	defer closeFn()
	log.Printf("Gateway connected to Ledger at %s", address)
	port := os.Getenv("HTTP_PORT")
	if port == "" {
		port = "8080"
	}
	server := &http.Server{Addr: net.JoinHostPort("", port), Handler: api.NewRouterWithTimeout(api.NewHandler(svc), timeout), ReadHeaderTimeout: 5 * time.Second}
	log.Printf("Gateway listening on %s", server.Addr)
	if err = server.ListenAndServe(); err != nil {
		log.Fatal(err)
	}
}
