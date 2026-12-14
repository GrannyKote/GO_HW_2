package grpcserver

import (
	"context"
	"encoding/json"
	"finance/shared/security"
	"fmt"
	"google.golang.org/grpc"
	"io"
	"ledger/internal/db"
	pb "ledger/ledger/v1"
	"ledger/testutil"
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

// Runs an actual Gateway process against a separate gRPC listener and real SQL.
// Redis is omitted through the test-only factory; no production flags are added.
func TestGatewayProcessThroughGRPCToPostgres(t *testing.T) {
	if os.Getenv("LEDGER_TEST_POSTGRES_ONLY") != "1" {
		t.Skip("requires a dedicated migrated test database and make build")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	svc, reset, closeFn, err := testutil.NewPostgres(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer closeFn()
	if err = reset(); err != nil {
		t.Fatal(err)
	}
	defer reset()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	secret := strings.Repeat("e", 32)
	tokens, _ := security.New(secret, time.Hour)
	token, _ := tokens.Issue(1)
	rpc := grpc.NewServer(grpc.UnaryInterceptor(tokens.Unary))
	pb.RegisterLedgerServiceServer(rpc, New(svc))
	go rpc.Serve(listener)
	defer rpc.Stop()
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := probe.Addr().(*net.TCPAddr).Port
	_ = probe.Close()
	binary := os.Getenv("GATEWAY_BINARY")
	if binary == "" {
		name := "gateway"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		binary, err = filepath.Abs(filepath.Join("../../../bin", name))
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err = os.Stat(binary); err != nil {
		t.Fatalf("build Gateway first (make build), or set GATEWAY_BINARY: %v", err)
	}
	command := exec.CommandContext(ctx, binary)
	command.Env = append(os.Environ(), "LEDGER_ADDR="+listener.Addr().String(), fmt.Sprintf("HTTP_PORT=%d", port), "REQUEST_TIMEOUT=200ms", "JWT_SECRET="+secret)
	logFile, err := os.Create(filepath.Join(t.TempDir(), "gateway.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer logFile.Close()
	command.Stdout = logFile
	command.Stderr = logFile
	if err = command.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = command.Process.Kill(); _ = command.Wait() }()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	client := &http.Client{Timeout: 3 * time.Second}
	ready := false
	for until := time.Now().Add(5 * time.Second); time.Now().Before(until); {
		response, e := client.Get(base + "/ping")
		if e == nil {
			_ = response.Body.Close()
			if response.StatusCode == 200 {
				ready = true
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !ready {
		t.Fatal("Gateway did not start")
	}
	request := func(method, path, body string, want int) []byte {
		t.Helper()
		r, e := http.NewRequestWithContext(ctx, method, base+path, strings.NewReader(body))
		if e != nil {
			t.Fatal(e)
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+token)
		response, e := client.Do(r)
		if e != nil {
			t.Fatal(e)
		}
		defer response.Body.Close()
		raw, e := io.ReadAll(response.Body)
		if e != nil || response.StatusCode != want {
			t.Fatalf("%s %s: status=%d body=%s err=%v", method, path, response.StatusCode, raw, e)
		}
		return raw
	}
	request("POST", "/api/budgets", `{"category":"food","limit":500}`, 201)
	request("GET", "/api/budgets", "", 200)
	request("POST", "/api/transactions", `{"amount":450,"category":"food","date":"2026-01-10"}`, 201)
	request("GET", "/api/transactions", "", 200)
	request("POST", "/api/transactions", `{"amount":100,"category":"food","date":"2026-01-10"}`, 409)
	request("POST", "/api/transactions", `{"amount":0,"category":"food"}`, 400)
	path := "/api/reports/summary?from=2026-01-01&to=2026-01-31"
	var report struct {
		GrandTotal float64 `json:"grand_total"`
	}
	if err = json.Unmarshal(request("GET", path, "", 200), &report); err != nil || report.GrandTotal != 450 {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	raw := request("POST", "/api/transactions/bulk?workers=4", `[{"amount":10,"category":"food","date":"2026-01-11"},{"amount":0,"category":"food"}]`, 200)
	var summary struct{ Accepted, Rejected int64 }
	if err = json.Unmarshal(raw, &summary); err != nil || summary.Accepted != 1 || summary.Rejected != 1 {
		t.Fatalf("bulk=%s err=%v", raw, err)
	}
	request("GET", "/api/reports/summary?from=bad&to=2026-01-31", "", 400)
	conn, err := db.Open(ctx, db.DSNFromEnv())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	lock, err := conn.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback()
	if _, err = lock.ExecContext(ctx, "LOCK TABLE expenses IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	request("GET", path, "", 504)
	if err = lock.Rollback(); err != nil {
		t.Fatal(err)
	}
	request("GET", path, "", 200)
	rpc.Stop()
	request("GET", "/api/transactions", "", 503)
	t.Log("HTTP -> gRPC -> PostgreSQL: CRUD, report, bulk, 400/409/504/503 verified")
}
