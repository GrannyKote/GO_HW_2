package grpcserver

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/alicebob/miniredis/v2"
	"io"
	"ledger/internal/db"
	"ledger/internal/repository/pg"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Three production processes, real PostgreSQL, and a Redis protocol test server.
// No production authentication bypasses or test-only application factories.
func TestThreeProcessAuthenticatedScenario(t *testing.T) {
	if os.Getenv("LEDGER_SYSTEM_TEST") != "1" || os.Getenv("LEDGER_TEST_POSTGRES_ONLY") != "1" {
		t.Skip("requires make build and isolated migrated database; set LEDGER_SYSTEM_TEST=1")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, err := db.Open(ctx, db.DSNFromEnv())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	repo := pg.New(conn, nil)
	if err = repo.Reset(ctx); err != nil {
		t.Fatal(err)
	}
	defer repo.Reset(ctx)
	redis := miniredis.RunT(t)
	port := func() string {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer listener.Close()
		return fmt.Sprint(listener.Addr().(*net.TCPAddr).Port)
	}
	ledgerPort, authPort, httpPort := port(), port(), port()
	secret := strings.Repeat("system-test-secret-", 3)
	start := func(name string, env ...string) func() {
		suffix := ""
		if runtime.GOOS == "windows" {
			suffix = ".exe"
		}
		binary, _ := filepath.Abs(filepath.Join("../../../bin", name+suffix))
		command := exec.CommandContext(ctx, binary)
		command.Env = append(os.Environ(), append([]string{"JWT_SECRET=" + secret}, env...)...)
		file, err := os.Create(filepath.Join(t.TempDir(), name+".log"))
		if err != nil {
			t.Fatal(err)
		}
		command.Stdout = file
		command.Stderr = file
		if err = command.Start(); err != nil {
			t.Fatal("build binaries first:", err)
		}
		stopped := false
		stop := func() {
			if !stopped {
				stopped = true
				_ = command.Process.Kill()
				_ = command.Wait()
				_ = file.Close()
				if t.Failed() {
					raw, _ := os.ReadFile(file.Name())
					t.Logf("%s log: %s", name, raw)
				}
			}
		}
		t.Cleanup(stop)
		return stop
	}
	start("auth", "AUTH_GRPC_PORT="+authPort)
	stopLedger := start("ledger", "GRPC_PORT="+ledgerPort, "REDIS_ADDR="+redis.Addr())
	start("gateway", "HTTP_PORT="+httpPort, "LEDGER_ADDR=127.0.0.1:"+ledgerPort, "AUTH_ADDR=127.0.0.1:"+authPort, "REQUEST_TIMEOUT=3s")
	base := "http://127.0.0.1:" + httpPort
	client := &http.Client{Timeout: 5 * time.Second}
	ready := false
	for deadline := time.Now().Add(6 * time.Second); time.Now().Before(deadline); {
		response, e := client.Get(base + "/ping")
		if e == nil {
			response.Body.Close()
			if response.StatusCode == 200 {
				ready = true
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !ready {
		t.Fatal("Gateway did not become ready")
	}
	request := func(method, path, body, token, content string, want int) []byte {
		t.Helper()
		r, err := http.NewRequestWithContext(ctx, method, base+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		if content == "" {
			content = "application/json"
		}
		r.Header.Set("Content-Type", content)
		response, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		raw, err := io.ReadAll(response.Body)
		if err != nil || response.StatusCode != want {
			t.Fatalf("%s %s: status=%d body=%s err=%v", method, path, response.StatusCode, raw, err)
		}
		return raw
	}
	request("GET", "/api/transactions", "", "", "", 401)
	email := fmt.Sprintf("system-%d@example.com", time.Now().UnixNano())
	credentials := fmt.Sprintf(`{"email":%q,"password":"system-password-123"}`, email)
	defer conn.ExecContext(context.Background(), `DELETE FROM users WHERE email IN ($1,$2)`, email, "other-"+email)
	raw := request("POST", "/auth/register", credentials, "", "", 201)
	var token struct {
		AccessToken string `json:"access_token"`
	}
	if err = json.Unmarshal(raw, &token); err != nil || token.AccessToken == "" {
		t.Fatal("missing JWT", err)
	}
	request("POST", "/auth/register", credentials, "", "", 409)
	request("POST", "/auth/login", strings.Replace(credentials, "system-password-123", "incorrect-password", 1), "", "", 401)
	request("POST", "/auth/login", credentials, "", "", 200)
	request("POST", "/api/budgets", `{"category":"food","limit":0.30}`, token.AccessToken, "", 201)
	request("POST", "/api/transactions", `{"amount":0.10,"category":"food","date":"2026-02-30"}`, token.AccessToken, "", 400)
	request("POST", "/api/transactions", `{"amount":0.001,"category":"food","date":"2026-01-01"}`, token.AccessToken, "", 400)
	request("POST", "/api/transactions", `{"amount":0.10,"category":"food","date":"2026-01-01"}`, token.AccessToken, "", 201)
	bulk := request("POST", "/api/transactions/bulk?workers=3", `[{"amount":0.10,"category":"food","date":"2026-01-02"},{"amount":0.10,"category":"food","date":"2026-01-03"},{"amount":0.10,"category":"food","date":"2026-01-04"}]`, token.AccessToken, "", 200)
	var progress struct{ Accepted, Rejected int }
	_ = json.Unmarshal(bulk, &progress)
	if progress.Accepted != 2 || progress.Rejected != 1 {
		t.Fatal(string(bulk))
	}
	request("POST", "/api/transactions", `{"amount":0.01,"category":"food","date":"2026-01-01"}`, token.AccessToken, "", 409)
	path := "/api/reports/summary?from=2026-01-01&to=2026-01-31"
	summary := request("GET", path, "", token.AccessToken, "", 200)
	var report struct {
		GrandTotal float64 `json:"grand_total"`
		Categories []struct {
			BudgetPercent float64 `json:"budget_percent"`
		} `json:"categories"`
	}
	_ = json.Unmarshal(summary, &report)
	if report.GrandTotal != 0.30 || len(report.Categories) != 1 || report.Categories[0].BudgetPercent != 100 {
		t.Fatal(string(summary))
	}
	request("GET", path, "", token.AccessToken, "", 200)
	exported := request("GET", "/api/transactions/export.csv", "", token.AccessToken, "", 200)
	if strings.Count(string(exported), "\n") != 4 {
		t.Fatal(string(exported))
	}
	request("POST", "/api/transactions/import.csv", "amount,category,description,date\n1.25,transport,Metro,2026-01-10\n", token.AccessToken, "text/csv", 200)
	other := request("POST", "/auth/register", strings.Replace(credentials, email, "other-"+email, 1), "", "", 201)
	var second struct {
		AccessToken string `json:"access_token"`
	}
	_ = json.Unmarshal(other, &second)
	isolated := request("GET", "/api/transactions", "", second.AccessToken, "", 200)
	if strings.TrimSpace(string(isolated)) != "[]" {
		t.Fatal("user data leaked:", string(isolated))
	}
	stopLedger()
	start("ledger", "GRPC_PORT="+ledgerPort, "REDIS_ADDR="+redis.Addr())
	// Reconnect through the same Gateway after restarting the Ledger process.
	persisted := false
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		r, _ := http.NewRequestWithContext(ctx, "GET", base+"/api/transactions", nil)
		r.Header.Set("Authorization", "Bearer "+token.AccessToken)
		response, e := client.Do(r)
		if e == nil {
			raw, _ := io.ReadAll(response.Body)
			response.Body.Close()
			if response.StatusCode == 200 {
				var items []any
				_ = json.Unmarshal(raw, &items)
				persisted = len(items) == 4
				if persisted {
					break
				}
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !persisted {
		t.Fatal("data not available after Ledger restart")
	}
	t.Logf("PASS: JWT registration/login, 401/400/409, exact decimal budget, bulk, report=0.30/100%%, cache, CSV import/export, user isolation, Ledger restart persistence")
}
