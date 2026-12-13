package api

// This fixture runs only in Gateway tests. It exercises HTTP -> real gRPC
// transport without importing Ledger's module or its storage implementation.
import (
	"context"
	"fmt"
	"gateway/internal/ledgerclient"
	pb "gateway/ledger/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"
	"net"
	"sync"
	"time"
)

type grpcFixture struct {
	pb.UnimplementedLedgerServiceServer
	mu           sync.Mutex
	budgets      map[string]*pb.Budget
	transactions []*pb.Transaction
}

func (s *grpcFixture) reset() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.budgets = map[string]*pb.Budget{}
	s.transactions = nil
	return nil
}
func startGRPCFixture() (func(), error) {
	fixture := &grpcFixture{}
	_ = fixture.reset()
	resetIntegration = fixture.reset
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	server := grpc.NewServer()
	pb.RegisterLedgerServiceServer(server, fixture)
	go server.Serve(listener)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	service, closeClient, err := ledgerclient.New(ctx, listener.Addr().String())
	if err != nil {
		server.Stop()
		return nil, err
	}
	testService = service
	return func() { closeClient(); server.Stop(); _ = listener.Close() }, nil
}
func (s *grpcFixture) AddTransaction(ctx context.Context, r *pb.CreateTransactionRequest) (*pb.Transaction, error) {
	if err := ctx.Err(); err != nil {
		return nil, status.FromContextError(err).Err()
	}
	tx := r.GetTransaction()
	if tx.GetAmount() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "transaction amount must be positive")
	}
	if tx.GetCategory() == "" {
		return nil, status.Error(codes.InvalidArgument, "transaction category must not be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if b, ok := s.budgets[tx.Category]; ok {
		var spent float64
		for _, stored := range s.transactions {
			if stored.Category == tx.Category {
				spent += stored.Amount
			}
		}
		if spent+tx.Amount > b.Limit {
			return nil, status.Error(codes.FailedPrecondition, "budget exceeded")
		}
	}
	stored := proto.Clone(tx).(*pb.Transaction)
	stored.Id = int64(len(s.transactions) + 1)
	s.transactions = append(s.transactions, stored)
	return stored, nil
}
func (s *grpcFixture) ListTransactions(context.Context, *emptypb.Empty) (*pb.ListTransactionsResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := &pb.ListTransactionsResponse{}
	for i := len(s.transactions) - 1; i >= 0; i-- {
		out.Transactions = append(out.Transactions, proto.Clone(s.transactions[i]).(*pb.Transaction))
	}
	return out, nil
}
func (s *grpcFixture) SetBudget(_ context.Context, r *pb.CreateBudgetRequest) (*pb.Budget, error) {
	b := r.GetBudget()
	if b.GetCategory() == "" {
		return nil, status.Error(codes.InvalidArgument, "budget category must not be empty")
	}
	if b.GetLimit() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "budget limit must be positive")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.budgets[b.Category] = proto.Clone(b).(*pb.Budget)
	return b, nil
}
func (s *grpcFixture) ListBudgets(context.Context, *emptypb.Empty) (*pb.ListBudgetsResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := &pb.ListBudgetsResponse{}
	for _, b := range s.budgets {
		out.Budgets = append(out.Budgets, proto.Clone(b).(*pb.Budget))
	}
	return out, nil
}
func (s *grpcFixture) GetReportSummary(ctx context.Context, r *pb.ReportSummaryRequest) (*pb.ReportSummaryResponse, error) {
	from, err := time.Parse("2006-01-02", r.GetFrom())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid from date: use YYYY-MM-DD")
	}
	to, err := time.Parse("2006-01-02", r.GetTo())
	if err != nil || from.After(to) {
		return nil, status.Error(codes.InvalidArgument, "invalid report range")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := &pb.ReportSummaryResponse{Totals: map[string]float64{}}
	for _, tx := range s.transactions {
		if tx.Date >= r.From && tx.Date <= r.To {
			out.Totals[tx.Category] += tx.Amount
		}
	}
	return out, nil
}
func (s *grpcFixture) BulkImport(ctx context.Context, r *pb.BulkImportRequest) (*pb.BulkImportResponse, error) {
	if r.Workers < 1 || r.Workers > 64 {
		return nil, status.Error(codes.InvalidArgument, "invalid workers")
	}
	out := &pb.BulkImportResponse{}
	for i, tx := range r.Transactions {
		_, err := s.AddTransaction(ctx, &pb.CreateTransactionRequest{Transaction: tx})
		if err != nil {
			out.Rejected++
			out.Errors = append(out.Errors, &pb.ImportError{Index: int32(i), Error: status.Convert(err).Message()})
		} else {
			out.Accepted++
		}
	}
	if out.Accepted+out.Rejected != int64(len(r.Transactions)) {
		return nil, fmt.Errorf("invalid fixture result")
	}
	return out, nil
}
