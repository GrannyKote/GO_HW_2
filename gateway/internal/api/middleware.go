package api

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"
)

func LoggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(start))
	})
}

const DefaultRequestTimeout = 2 * time.Second

// CancellationGrace lets cooperative handlers return a final partial summary.
const CancellationGrace = 100 * time.Millisecond

// RequestTimeoutFromEnv rejects invalid configuration instead of silently disabling timeouts.
func RequestTimeoutFromEnv() (time.Duration, error) {
	value := os.Getenv("REQUEST_TIMEOUT")
	if value == "" {
		return DefaultRequestTimeout, nil
	}
	duration, err := time.ParseDuration(value)
	if err != nil || duration <= 0 {
		return 0, fmt.Errorf("REQUEST_TIMEOUT must be a positive duration, for example 2s or 50ms")
	}
	return duration, nil
}

// bufferedResponse belongs exclusively to the handler goroutine. The caller
// reads it only after done; on timeout it is discarded, including late writes.
// This middleware is intended for bounded JSON API responses, not streaming.
type bufferedResponse struct {
	header http.Header
	body   bytes.Buffer
	status int
}

func (b *bufferedResponse) Header() http.Header { return b.header }
func (b *bufferedResponse) WriteHeader(status int) {
	if b.status == 0 {
		b.status = status
	}
}
func (b *bufferedResponse) Write(p []byte) (int, error) {
	if b.status == 0 {
		b.status = http.StatusOK
	}
	return b.body.Write(p)
}

func TimeoutMiddleware(timeout time.Duration) func(http.Handler) http.Handler {
	if timeout <= 0 {
		panic("request timeout must be positive")
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx, cancel := context.WithTimeout(r.Context(), timeout)
			defer cancel()
			if ctx.Err() != nil {
				writeError(w, http.StatusGatewayTimeout, "request canceled or timed out")
				return
			}
			response := &bufferedResponse{header: make(http.Header)}
			done := make(chan struct{})
			panicked := make(chan any, 1)
			go func() {
				defer close(done)
				defer func() {
					if value := recover(); value != nil {
						panicked <- value
					}
				}()
				next.ServeHTTP(response, r.WithContext(ctx))
			}()

			select {
			case <-ctx.Done():
				grace := time.NewTimer(CancellationGrace)
				defer grace.Stop()
				select {
				case <-done:
				case <-grace.C:
					writeError(w, http.StatusGatewayTimeout, "request canceled or timed out")
					return
				}
			case <-done:
			}
			select {
			case value := <-panicked:
				panic(value)
			default:
			}
			if ctx.Err() != nil && response.status != http.StatusGatewayTimeout {
				writeError(w, http.StatusGatewayTimeout, "request canceled or timed out")
				return
			}
			for key, values := range response.header {
				w.Header()[key] = append([]string(nil), values...)
			}
			if response.status == 0 {
				response.status = http.StatusOK
			}
			w.WriteHeader(response.status)
			_, _ = w.Write(response.body.Bytes())

		})
	}
}
