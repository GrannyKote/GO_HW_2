package main

import (
	"context"
	"finance/shared/security"
	"gateway/internal/api"
	"gateway/internal/authclient"
	"gateway/internal/ledgerclient"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

func main() {
	tokens, err := security.FromEnv()
	if err != nil {
		log.Fatal(err)
	}
	authAddress := os.Getenv("AUTH_ADDR")
	if authAddress == "" {
		authAddress = "127.0.0.1:50052"
	}
	authClient, closeAuth, err := authclient.New(authAddress)
	if err != nil {
		log.Fatal(err)
	}
	defer closeAuth()
	timeout, err := api.RequestTimeoutFromEnv()
	if err != nil {
		log.Fatal(err)
	}
	address := os.Getenv("LEDGER_ADDR")
	if address == "" {
		address = "127.0.0.1:50051"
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
	server := &http.Server{Addr: net.JoinHostPort("", port), Handler: api.NewAuthenticatedRouter(api.NewHandler(svc), authClient, tokens, timeout), ReadHeaderTimeout: 5 * time.Second}
	log.Printf("Gateway listening on %s", server.Addr)
	if err = server.ListenAndServe(); err != nil {
		log.Fatal(err)
	}
}
