package api

import (
	"context"
	"encoding/json"
	ledger "gateway/internal/ledgerclient"
	"net/http/httptest"
	"os/exec"
	"testing"
	"time"
)

func TestReportCURL(t *testing.T) {
	requireIntegration(t)
	if err := resetIntegration(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resetIntegration() })
	ctx := context.Background()
	for _, tx := range []ledger.Transaction{{Amount: 12.5, Category: "food", Date: "2026-01-01"}, {Amount: 20, Category: "transport", Date: "2026-01-31"}, {Amount: 999, Category: "food", Date: "2025-12-31"}} {
		if _, err := testService.AddTransaction(ctx, tx); err != nil {
			t.Fatal(err)
		}
	}
	curl, err := exec.LookPath("curl")
	if err != nil {
		t.Skip("curl is not installed")
	}
	server := newTestServer()
	defer server.Close()
	output, err := exec.Command(curl, "--silent", "--show-error", "--fail", "--max-time", "5", server.URL+"/api/reports/summary?from=2026-01-01&to=2026-01-31").Output()
	if err != nil {
		t.Fatal(err)
	}
	var report ledger.ReportSummary
	if err = json.Unmarshal(output, &report); err != nil || report.GrandTotal != 32.5 || len(report.Categories) != 2 {
		t.Fatalf("body=%s err=%v", output, err)
	}
	t.Logf("curl successful report: %s", output)
	// Model a slow dependency deterministically; the normal request above uses real SQL.
	slow := reportService{report: func(ctx context.Context, from, to string) (ledger.ReportSummary, error) {
		timer := time.NewTimer(200 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ledger.ReportSummary{}, ctx.Err()
		case <-timer.C:
			return testService.GetReportSummary(ctx, from, to)
		}
	}}
	short := httptest.NewServer(NewRouterWithTimeout(NewHandler(slow), 50*time.Millisecond))
	defer short.Close()
	output, err = exec.Command(curl, "--silent", "--show-error", "--max-time", "5", "--write-out", "\n%{http_code}", short.URL+"/api/reports/summary?from=2026-01-01&to=2026-01-31").Output()
	if err != nil {
		t.Fatal(err)
	}
	if string(output) != "{\"error\":\"request canceled or timed out\"}\n\n504" {
		t.Fatalf("timeout response=%q", output)
	}
	t.Logf("curl timeout response: %s", output)
}
