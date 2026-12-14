package ledgerclient

import (
	"context"
	"errors"
	pb "gateway/ledger/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"testing"
)

type stubRPC struct {
	pb.LedgerServiceClient
	err error
}

func (s stubRPC) AddTransaction(context.Context, *pb.CreateTransactionRequest, ...grpc.CallOption) (*pb.Transaction, error) {
	return nil, s.err
}
func (s stubRPC) BulkImport(context.Context, *pb.BulkImportRequest, ...grpc.CallOption) (*pb.BulkImportResponse, error) {
	return nil, s.err
}
func TestStatusMapping(t *testing.T) {
	for _, code := range []codes.Code{codes.InvalidArgument, codes.FailedPrecondition, codes.Aborted, codes.DeadlineExceeded, codes.Canceled, codes.Internal, codes.Unavailable, codes.Unauthenticated} {
		c := &client{rpc: stubRPC{err: status.Error(code, "private transport details")}}
		_, err := c.AddTransaction(context.Background(), Transaction{})
		switch code {
		case codes.InvalidArgument:
			var validation ValidationError
			if !errors.As(err, &validation) {
				t.Fatalf("code=%v err=%v", code, err)
			}
		case codes.FailedPrecondition, codes.Aborted:
			if !errors.Is(err, ErrBudgetExceeded) {
				t.Fatal(err)
			}
		case codes.DeadlineExceeded:
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal(err)
			}
		case codes.Canceled:
			if !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
		case codes.Unavailable:
			if !errors.Is(err, ErrUnavailable) {
				t.Fatal(err)
			}
		case codes.Unauthenticated:
			if !errors.Is(err, ErrUnauthorized) {
				t.Fatal(err)
			}
		default:
			if err.Error() != "internal server error" {
				t.Fatal(err)
			}
		}
	}
}
func TestBulkSummaryMayBeUnavailable(t *testing.T) {
	c := &client{rpc: stubRPC{err: status.Error(codes.DeadlineExceeded, "deadline")}}
	summary, err := c.BulkImport(context.Background(), []Transaction{{Amount: 1}}, 4)
	if !errors.Is(err, context.DeadlineExceeded) || summary.Errors != nil {
		t.Fatalf("summary=%+v err=%v", summary, err)
	}
	st, err := status.New(codes.Canceled, "canceled").WithDetails(&pb.BulkImportResponse{Accepted: 2, Unprocessed: 1})
	if err != nil {
		t.Fatal(err)
	}
	c.rpc = stubRPC{err: st.Err()}
	summary, err = c.BulkImport(context.Background(), nil, 4)
	if !errors.Is(err, context.Canceled) || summary.Accepted != 2 || summary.Unprocessed != 1 || summary.Errors == nil {
		t.Fatalf("summary=%+v err=%v", summary, err)
	}
}
