# syntax=docker/dockerfile:1
FROM golang:1.27-alpine AS builder
ENV CGO_ENABLED=0 GOWORK=off GOTOOLCHAIN=local
WORKDIR /src/ledger
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -trimpath -ldflags="-s -w" -o /out/ledger .

FROM alpine:3.24 AS runner
RUN apk add --no-cache ca-certificates && addgroup -S app && adduser -S -G app app
WORKDIR /app
COPY --from=builder /out/ledger /app/ledger
COPY budgets.json /app/budgets.json
USER app:app
CMD ["/app/ledger"]
