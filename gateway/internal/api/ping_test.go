package api

import (
	"net/http/httptest"
	"testing"
)

func TestPing(t *testing.T) {
	// The liveness handler does not call Ledger or storage.
	w := httptest.NewRecorder()
	NewRouter(NewHandler(nil)).ServeHTTP(w, httptest.NewRequest("GET", "/ping", nil))
	if w.Code != 200 || w.Body.String() != "pong" || w.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatalf("status=%d body=%q headers=%v", w.Code, w.Body.String(), w.Header())
	}
}
