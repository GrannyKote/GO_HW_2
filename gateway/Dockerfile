# syntax=docker/dockerfile:1
FROM golang:1.27-alpine AS builder
ENV CGO_ENABLED=0 GOWORK=off GOTOOLCHAIN=local

# The named ledger context preserves the local replace ledger => ../ledger.
WORKDIR /src/ledger
COPY --from=ledger go.mod go.sum ./
WORKDIR /src/gateway
COPY go.mod go.sum ./
RUN go mod download

COPY --from=ledger . /src/ledger/
COPY . .
RUN go build -trimpath -ldflags="-s -w" -o /out/gateway .

FROM alpine:3.24 AS runner
RUN apk add --no-cache ca-certificates && addgroup -S app && adduser -S -G app app
WORKDIR /app
COPY --from=builder /out/gateway /app/gateway
USER app:app
EXPOSE 8080
CMD ["/app/gateway"]
