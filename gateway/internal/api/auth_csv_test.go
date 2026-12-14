package api

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"finance/shared/security"
	authpb "gateway/auth/v1"
	ledger "gateway/internal/ledgerclient"
	"google.golang.org/grpc"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type authStub struct {
	authpb.AuthServiceClient
	called bool
}

func (s *authStub) Register(context.Context, *authpb.Credentials, ...grpc.CallOption) (*authpb.TokenResponse, error) {
	s.called = true
	return &authpb.TokenResponse{AccessToken: "token", TokenType: "Bearer", ExpiresIn: 3600}, nil
}

type csvService struct {
	ledger.Service
	items []ledger.Transaction
}

func (s csvService) ListTransactions(context.Context) ([]ledger.Transaction, error) {
	return s.items, nil
}
func (s csvService) BulkImport(_ context.Context, items []ledger.Transaction, _ int) (ledger.ImportSummary, error) {
	return ledger.ImportSummary{Accepted: int64(len(items)), Errors: []ledger.ImportError{}}, nil
}
func TestAuthenticatedAPIAndCSV(t *testing.T) {
	tokens, _ := security.New(strings.Repeat("x", 32), time.Hour)
	token, _ := tokens.Issue(7)
	auth := &authStub{}
	router := NewAuthenticatedRouter(NewHandler(csvService{items: []ledger.Transaction{{Amount: 0.29, Category: "food", Description: "a,b", Date: "2026-01-01"}}}), auth, tokens, time.Second)
	for _, path := range []string{"/api/transactions", "/api/transactions/export.csv", "/api/reports/summary"} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 401 {
			t.Fatal(path, w.Code)
		}
	}
	r := httptest.NewRequest("GET", "/api/transactions/export.csv", nil)
	r.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	records, err := csv.NewReader(w.Body).ReadAll()
	if err != nil || w.Code != 200 || len(records) != 2 || records[1][2] != "a,b" {
		t.Fatal(w.Code, records, err)
	}
	r = httptest.NewRequest("POST", "/api/transactions/import.csv", strings.NewReader("amount,category,description,date\n0.29,food,lunch,2026-01-01\n"))
	r.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, r)
	var summary ledger.ImportSummary
	_ = json.Unmarshal(w.Body.Bytes(), &summary)
	if w.Code != 200 || summary.Accepted != 1 {
		t.Fatal(w.Code, w.Body)
	}
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("POST", "/auth/register", strings.NewReader(`{"email":"x@example.com","password":"password-123"}`)))
	if w.Code != 201 || !auth.called {
		t.Fatal(w.Code, w.Body)
	}
	for _, body := range []string{`{} {}`, `{"unknown":1}`} {
		w = httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("POST", "/auth/register", strings.NewReader(body)))
		if w.Code != 400 {
			t.Fatal(w.Code)
		}
	}
}
