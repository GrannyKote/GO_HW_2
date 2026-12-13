package api

import (
	"context"
	"encoding/json"
	ledger "gateway/internal/ledgerclient"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type bulkService struct {
	ledger.Service
	importFn func(context.Context, []ledger.Transaction, int) (ledger.ImportSummary, error)
}

func (s bulkService) BulkImport(ctx context.Context, items []ledger.Transaction, workers int) (ledger.ImportSummary, error) {
	return s.importFn(ctx, items, workers)
}
func TestBulkHTTPContract(t *testing.T) {
	for _, query := range []string{"", "?workers=2"} {
		t.Run(query, func(t *testing.T) {
			svc := bulkService{importFn: func(ctx context.Context, items []ledger.Transaction, workers int) (ledger.ImportSummary, error) {
				want := 4
				if query != "" {
					want = 2
				}
				if workers != want || len(items) != 2 || items[0].Amount != 10 || items[0].Category != "food" {
					t.Errorf("workers=%d items=%+v", workers, items)
				}
				if _, ok := ctx.Deadline(); !ok {
					t.Error("missing deadline")
				}
				return ledger.ImportSummary{Accepted: 1, Rejected: 1, Errors: []ledger.ImportError{{Index: 1, Error: "transaction amount must be positive"}}}, nil
			}}
			w := httptest.NewRecorder()
			NewRouter(NewHandler(svc)).ServeHTTP(w, httptest.NewRequest("POST", "/api/transactions/bulk"+query, strings.NewReader(`[{"amount":10,"category":"food","date":"2026-01-01"},{"amount":0,"category":"food"}]`)))
			if w.Code != 200 {
				t.Fatalf("status=%d body=%s", w.Code, w.Body)
			}
			var summary ledger.ImportSummary
			if err := json.Unmarshal(w.Body.Bytes(), &summary); err != nil || summary.Accepted != 1 || summary.Rejected != 1 || summary.Errors[0].Index != 1 {
				t.Fatalf("summary=%+v err=%v", summary, err)
			}
		})
	}
}
func TestBulkHTTPBadInputs(t *testing.T) {
	for _, tc := range []struct{ query, body string }{{"", `null`}, {"", `{}`}, {"", `[`}, {"", `[] []`}, {"", `[1]`}, {"?workers=0", `[]`}, {"?workers=-1", `[]`}, {"?workers=65", `[]`}, {"?workers=abc", `[]`}, {"?workers=", `[]`}, {"?workers=1&workers=2", `[]`}} {
		w := httptest.NewRecorder()
		NewRouter(NewHandler(nil)).ServeHTTP(w, httptest.NewRequest("POST", "/api/transactions/bulk"+tc.query, strings.NewReader(tc.body)))
		if w.Code != 400 {
			t.Fatalf("query=%q body=%q status=%d", tc.query, tc.body, w.Code)
		}
	}
}
func TestBulkHTTPTimeoutPreservesPartialSummary(t *testing.T) {
	exited := make(chan struct{})
	svc := bulkService{importFn: func(ctx context.Context, _ []ledger.Transaction, _ int) (ledger.ImportSummary, error) {
		defer close(exited)
		<-ctx.Done()
		return ledger.ImportSummary{Accepted: 1, Rejected: 1, Unprocessed: 1, Errors: []ledger.ImportError{{Index: 1, Error: ctx.Err().Error()}}}, ctx.Err()
	}}
	w := httptest.NewRecorder()
	NewRouterWithTimeout(NewHandler(svc), 20*time.Millisecond).ServeHTTP(w, httptest.NewRequest("POST", "/api/transactions/bulk", strings.NewReader(`[{},{},{}]`)))
	var body struct {
		Error string `json:"error"`
		ledger.ImportSummary
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != 504 || body.Error != "request canceled or timed out" || body.Accepted != 1 || body.Rejected != 1 || body.Unprocessed != 1 {
		t.Fatalf("status=%d body=%s err=%v", w.Code, w.Body, err)
	}
	select {
	case <-exited:
	default:
		t.Fatal("handler has not exited")
	}
}
func TestTimeoutGraceIsBounded(t *testing.T) {
	release := make(chan struct{})
	exited := make(chan struct{})
	handler := TimeoutMiddleware(10 * time.Millisecond)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release; close(exited) }))
	done := make(chan struct{})
	w := httptest.NewRecorder()
	go func() { handler.ServeHTTP(w, httptest.NewRequest("GET", "/", nil)); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		close(release)
		t.Fatal("timeout waited indefinitely")
	}
	close(release)
	<-exited
	if w.Code != 504 {
		t.Fatalf("status=%d", w.Code)
	}
}
