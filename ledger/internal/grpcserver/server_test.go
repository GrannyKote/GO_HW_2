package grpcserver

import (
	"context"
	"errors"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	pb "ledger/ledger/v1"
	"ledger/service"
	"net"
	"testing"
	"time"
)

type stubService struct {
	service.Service
	add  func(context.Context, service.Transaction) (service.Transaction, error)
	bulk func(context.Context, []service.Transaction, int) (service.ImportSummary, error)
}

func (s stubService) AddTransaction(ctx context.Context, tx service.Transaction) (service.Transaction, error) {
	return s.add(ctx, tx)
}
func (s stubService) BulkImport(ctx context.Context, items []service.Transaction, workers int) (service.ImportSummary, error) {
	return s.bulk(ctx, items, workers)
}
func wireClient(t *testing.T, svc service.Service) pb.LedgerServiceClient {
	t.Helper()
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer()
	pb.RegisterLedgerServiceServer(server, New(svc))
	go server.Serve(listener)
	conn, err := grpc.NewClient("passthrough:///test", grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return listener.Dial() }))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(); server.Stop(); _ = listener.Close() })
	return pb.NewLedgerServiceClient(conn)
}
func TestDomainErrorsOverGRPC(t *testing.T) {
	for _, tc := range []struct {
		name    string
		err     error
		code    codes.Code
		message string
	}{
		{"validation", service.ValidationError{Err: errors.New("invalid amount")}, codes.InvalidArgument, "invalid amount"},
		{"budget", service.ErrBudgetExceeded, codes.FailedPrecondition, "budget exceeded"},
		{"internal", errors.New("private database details"), codes.Internal, "internal server error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := wireClient(t, stubService{add: func(context.Context, service.Transaction) (service.Transaction, error) {
				return service.Transaction{}, tc.err
			}})
			_, err := client.AddTransaction(context.Background(), &pb.CreateTransactionRequest{})
			if status.Code(err) != tc.code || status.Convert(err).Message() != tc.message {
				t.Fatalf("error=%v", err)
			}
		})
	}
}
func TestGRPCDeadlineCancelsService(t *testing.T) {
	started := make(chan struct{})
	stopped := make(chan struct{})
	client := wireClient(t, stubService{add: func(ctx context.Context, _ service.Transaction) (service.Transaction, error) {
		close(started)
		<-ctx.Done()
		close(stopped)
		return service.Transaction{}, ctx.Err()
	}})
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_, err := client.AddTransaction(ctx, &pb.CreateTransactionRequest{})
	if status.Code(err) != codes.DeadlineExceeded {
		t.Fatalf("error=%v", err)
	}
	select {
	case <-started:
	default:
		t.Fatal("RPC never entered service")
	}
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("service did not receive cancellation")
	}
}
func TestBulkPartialResultInStatusDetails(t *testing.T) {
	client := wireClient(t, stubService{bulk: func(context.Context, []service.Transaction, int) (service.ImportSummary, error) {
		return service.ImportSummary{Accepted: 1, Rejected: 1, Unprocessed: 2, Errors: []service.ImportError{{Index: 1, Error: "canceled"}}}, context.Canceled
	}})
	_, err := client.BulkImport(context.Background(), &pb.BulkImportRequest{Workers: 4})
	st := status.Convert(err)
	if st.Code() != codes.Canceled {
		t.Fatal(err)
	}
	details := st.Details()
	if len(details) != 1 {
		t.Fatalf("details=%v", details)
	}
	summary, ok := details[0].(*pb.BulkImportResponse)
	if !ok || summary.GetAccepted() != 1 || summary.GetRejected() != 1 || summary.GetUnprocessed() != 2 || summary.GetErrors()[0].GetIndex() != 1 {
		t.Fatalf("summary=%v", summary)
	}
}
