package api

import (
	"context"
	"errors"
	ledger "gateway/internal/ledgerclient"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type failingService struct {
	ledger.Service
	err error
}

func (s failingService) AddTransaction(context.Context, ledger.Transaction) (ledger.Transaction, error) {
	return ledger.Transaction{}, s.err
}
func (s failingService) SetBudget(context.Context, ledger.Budget) error { return s.err }
func TestServiceErrorHTTPMapping(t *testing.T) {
	for _, tc := range []struct {
		name, path, body string
		err              error
		status           int
		message          string
	}{
		{"transaction validation", "/api/transactions", `{}`, ledger.ValidationError{Err: errors.New("transaction amount must be positive")}, 400, "transaction amount must be positive"},
		{"budget validation", "/api/budgets", `{}`, ledger.ValidationError{Err: errors.New("budget limit must be positive")}, 400, "budget limit must be positive"},
		{"budget exceeded", "/api/transactions", `{}`, ledger.ErrBudgetExceeded, 409, "budget exceeded"},
		{"storage failure", "/api/transactions", `{}`, errors.New("private storage details"), 500, "internal server error"},
		{"unavailable", "/api/transactions", `{}`, ledger.ErrUnavailable, 503, "ledger service unavailable"},
		{"expired in transit", "/api/transactions", `{}`, ledger.ErrUnauthorized, 401, "valid bearer token required"},
		{"invalid JSON", "/api/transactions", `{`, nil, 400, "invalid JSON body"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
			w := httptest.NewRecorder()
			NewRouter(NewHandler(failingService{err: tc.err})).ServeHTTP(w, r)
			if w.Code != tc.status {
				t.Fatalf("status=%d body=%s", w.Code, w.Body)
			}
			if got := decodeError(t, w.Body); got != tc.message {
				t.Fatalf("message=%q", got)
			}
		})
	}
}
