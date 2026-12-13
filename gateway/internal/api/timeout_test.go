package api

import (
	"context"
	"errors"
	ledger "gateway/internal/ledgerclient"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type reportService struct {
	ledger.Service
	report func(context.Context, string, string) (ledger.ReportSummary, error)
}

func (s reportService) GetReportSummary(ctx context.Context, from, to string) (ledger.ReportSummary, error) {
	return s.report(ctx, from, to)
}

func TestReportHTTPTimeoutAndWorkerExit(t *testing.T) {
	exited := make(chan struct{})
	svc := reportService{report: func(ctx context.Context, _, _ string) (ledger.ReportSummary, error) {
		defer close(exited)
		<-ctx.Done()
		return ledger.ReportSummary{}, ctx.Err()
	}}
	w := httptest.NewRecorder()
	NewRouterWithTimeout(NewHandler(svc), 20*time.Millisecond).ServeHTTP(w, httptest.NewRequest("GET", "/api/reports/summary?from=2026-01-01&to=2026-01-31", nil))
	if w.Code != 504 || decodeError(t, w.Body) != "request canceled or timed out" {
		t.Fatalf("response=%v", w)
	}
	select {
	case <-exited:
	case <-time.After(time.Second):
		t.Fatal("handler did not exit after cancellation")
	}
}

func TestTimeoutAppliesToAllRoutes(t *testing.T) {
	for _, path := range []string{"/api/transactions", "/api/budgets", "/api/reports/summary"} {
		t.Run(path, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			w := httptest.NewRecorder()
			NewRouter(NewHandler(nil)).ServeHTTP(w, httptest.NewRequest("GET", path, nil).WithContext(ctx))
			if w.Code != 504 {
				t.Fatalf("status=%d", w.Code)
			}
		})
	}
}

func TestTimeoutDiscardsPartialAndLateResponse(t *testing.T) {
	exited := make(chan struct{})
	handler := TimeoutMiddleware(10 * time.Millisecond)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(exited)
		w.Header().Set("X-Partial", "discard")
		w.WriteHeader(201)
		_, _ = w.Write([]byte("partial"))
		<-r.Context().Done()
		_, _ = w.Write([]byte("late"))
	}))
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	<-exited
	if w.Code != 504 || w.Header().Get("X-Partial") != "" || decodeError(t, w.Body) != "request canceled or timed out" {
		t.Fatalf("response=%v", w)
	}
}

func TestReportSuccessAndErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		status int
	}{
		{"success", nil, 200},
		{"bad date", ledger.ValidationError{Err: errors.New("invalid from date: use YYYY-MM-DD")}, 400},
		{"canceled", context.Canceled, 504}, {"deadline", context.DeadlineExceeded, 504},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := reportService{report: func(ctx context.Context, from, to string) (ledger.ReportSummary, error) {
				if _, ok := ctx.Deadline(); !ok {
					t.Error("request deadline is missing")
				}
				if from != "2026-01-01" || to != "2026-01-31" {
					t.Error("period not forwarded")
				}
				return ledger.ReportSummary{From: from, To: to, GrandTotal: 12.5}, tc.err
			}}
			w := httptest.NewRecorder()
			NewRouter(NewHandler(svc)).ServeHTTP(w, httptest.NewRequest("GET", "/api/reports/summary?from=2026-01-01&to=2026-01-31", nil))
			if w.Code != tc.status {
				t.Fatalf("status=%d body=%s", w.Code, w.Body)
			}
		})
	}
}

func TestRequestTimeoutConfig(t *testing.T) {
	for _, tc := range []struct {
		value   string
		want    time.Duration
		invalid bool
	}{{"", 2 * time.Second, false}, {"50ms", 50 * time.Millisecond, false}, {"0s", 0, true}, {"-1s", 0, true}, {"oops", 0, true}} {
		t.Setenv("REQUEST_TIMEOUT", tc.value)
		got, err := RequestTimeoutFromEnv()
		if (err != nil) != tc.invalid || got != tc.want {
			t.Fatalf("value=%q duration=%v err=%v", tc.value, got, err)
		}
	}
}
