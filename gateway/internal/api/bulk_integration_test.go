package api

import (
	"context"
	"encoding/json"
	ledger "gateway/internal/ledgerclient"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
)

func TestBulkImportCURL(t *testing.T) {
	requireIntegration(t)
	if err := resetIntegration(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resetIntegration() })
	if err := testService.SetBudget(context.Background(), ledger.Budget{Category: "food", Limit: 100}); err != nil {
		t.Fatal(err)
	}
	requests := make([]CreateTransactionRequest, 21)
	for i := range 20 {
		requests[i] = CreateTransactionRequest{Amount: 10, Category: "food", Date: "2026-01-01"}
	}
	requests[20] = CreateTransactionRequest{Amount: 0, Category: "food", Date: "2026-01-01"}
	data, err := json.Marshal(requests)
	if err != nil {
		t.Fatal(err)
	}
	curl, err := exec.LookPath("curl")
	if err != nil {
		t.Skip("curl is not installed")
	}
	server := httptest.NewServer(NewRouter(NewHandler(testService)))
	defer server.Close()
	command := exec.Command(curl, "--silent", "--show-error", "--fail", "--max-time", "5", "--header", "Content-Type: application/json", "--data-binary", "@-", server.URL+"/api/transactions/bulk?workers=8")
	command.Stdin = strings.NewReader(string(data))
	output, err := command.Output()
	if err != nil {
		t.Fatal(err)
	}
	var summary ledger.ImportSummary
	if err = json.Unmarshal(output, &summary); err != nil || summary.Accepted != 10 || summary.Rejected != 11 || summary.Unprocessed != 0 || len(summary.Errors) != 11 {
		t.Fatalf("body=%s err=%v", output, err)
	}
	stored, err := testService.ListTransactions(context.Background())
	if err != nil || len(stored) != 10 {
		t.Fatalf("stored=%d err=%v", len(stored), err)
	}
	t.Logf("curl bulk response: %s", output)
}
