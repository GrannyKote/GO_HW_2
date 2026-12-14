# syntax=docker/dockerfile:1
FROM golang:1.27-alpine AS builder
ENV CGO_ENABLED=0 GOWORK=off GOTOOLCHAIN=local
WORKDIR /src/ledger
COPY shared /src/shared
COPY ledger/go.mod ledger/go.sum ./
RUN go mod download
COPY ledger .
RUN go build -trimpath -ldflags="-s -w" -o /out/ledger .
RUN go build -trimpath -ldflags="-s -w" -o /out/migrate ./cmd/migrate

FROM alpine:3.24 AS runner
RUN apk add --no-cache ca-certificates && addgroup -S app && adduser -S -G app app
WORKDIR /app
COPY --from=builder /out/ledger /app/ledger
COPY --from=builder /out/migrate /app/migrate
USER app:app
EXPOSE 50051
CMD ["/app/ledger"]
