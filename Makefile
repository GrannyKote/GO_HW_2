.DEFAULT_GOAL := build
-include .env
export
GO ?= go
GOOSE ?= goose
PROTOC ?= protoc
PROTOC_FLAGS ?=
CGO_ENABLED ?= 0
EXE := $(shell $(GO) env GOEXE)

.PHONY: build test test-race migrate-up migrate-down compose-up compose-down logs proto
build:
	$(GO) -C auth build -trimpath -o ../bin/auth$(EXE) .
	$(GO) -C ledger build -trimpath -o ../bin/migrate$(EXE) ./cmd/migrate
	$(GO) -C gateway build -trimpath -o ../bin/gateway$(EXE) .
	$(GO) -C ledger build -trimpath -o ../bin/ledger$(EXE) .

test:
	$(GO) test -p 1 -coverprofile=cover.out ./shared/... ./auth/... ./ledger/... ./gateway/...

test-race: export CGO_ENABLED = 1
test-race:
	$(GO) test -race -p 1 ./shared/... ./auth/... ./ledger/... ./gateway/...

migrate-up:
	$(if $(DATABASE_URL),,$(error Set DATABASE_URL in .env or environment))
	$(GO) run ./ledger/cmd/migrate

migrate-down:
	$(if $(DATABASE_URL),,$(error Set DATABASE_URL in .env or environment))
	$(GOOSE) -dir ./ledger/migrations postgres "$(DATABASE_URL)" down

compose-up:
	docker compose up -d --build --wait

compose-down:
	docker compose down

logs:
	docker compose logs -f gateway ledger auth db

proto:
	$(PROTOC) -I ./proto $(PROTOC_FLAGS) --go_out=./auth --go_opt=paths=source_relative --go-grpc_out=./auth --go-grpc_opt=paths=source_relative proto/auth/v1/auth.proto
	$(PROTOC) -I ./proto $(PROTOC_FLAGS) --go_out=./gateway --go_opt=paths=source_relative --go-grpc_out=./gateway --go-grpc_opt=paths=source_relative proto/auth/v1/auth.proto
	$(PROTOC) -I ./proto $(PROTOC_FLAGS) --go_out=./ledger --go_opt=paths=source_relative --go-grpc_out=./ledger --go-grpc_opt=paths=source_relative proto/ledger/v1/ledger.proto
	$(PROTOC) -I ./proto $(PROTOC_FLAGS) --go_out=./gateway --go_opt=paths=source_relative --go-grpc_out=./gateway --go-grpc_opt=paths=source_relative proto/ledger/v1/ledger.proto
