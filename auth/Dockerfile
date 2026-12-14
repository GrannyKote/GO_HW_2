FROM golang:1.27-alpine AS builder
ENV CGO_ENABLED=0 GOWORK=off GOTOOLCHAIN=local
WORKDIR /src/auth
COPY shared /src/shared
COPY auth/go.mod auth/go.sum ./
RUN go mod download
COPY auth .
RUN go build -trimpath -ldflags="-s -w" -o /out/auth .
FROM alpine:3.24
RUN apk add --no-cache ca-certificates && addgroup -S app && adduser -S -G app app
WORKDIR /app
COPY --from=builder /out/auth /app/auth
USER app:app
CMD ["/app/auth"]
