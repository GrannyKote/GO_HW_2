package grpcserver

import (
	"context"
	"errors"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	pb "ledger/ledger/v1"
	"ledger/service"
)

type Server struct {
	pb.UnimplementedLedgerServiceServer
	service service.Service
}

func New(s service.Service) *Server { return &Server{service: s} }
func transportError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return status.FromContextError(err).Err()
	}
	var validation service.ValidationError
	if errors.As(err, &validation) {
		return status.Error(codes.InvalidArgument, err.Error())
	}
	if errors.Is(err, service.ErrBudgetExceeded) {
		return status.Error(codes.FailedPrecondition, "budget exceeded")
	}
	return status.Error(codes.Internal, "internal server error")
}
func transaction(tx *pb.Transaction) service.Transaction {
	return service.Transaction{ID: int(tx.GetId()), Amount: tx.GetAmount(), Category: tx.GetCategory(), Description: tx.GetDescription(), Date: tx.GetDate()}
}
func wireTransaction(tx service.Transaction) *pb.Transaction {
	return &pb.Transaction{Id: int64(tx.ID), Amount: tx.Amount, Category: tx.Category, Description: tx.Description, Date: tx.Date}
}
func (s *Server) AddTransaction(ctx context.Context, r *pb.CreateTransactionRequest) (*pb.Transaction, error) {
	tx, err := s.service.AddTransaction(ctx, transaction(r.GetTransaction()))
	if err != nil {
		return nil, transportError(err)
	}
	return wireTransaction(tx), nil
}
func (s *Server) ListTransactions(ctx context.Context, _ *emptypb.Empty) (*pb.ListTransactionsResponse, error) {
	items, err := s.service.ListTransactions(ctx)
	if err != nil {
		return nil, transportError(err)
	}
	out := &pb.ListTransactionsResponse{}
	for _, tx := range items {
		out.Transactions = append(out.Transactions, wireTransaction(tx))
	}
	return out, nil
}
func (s *Server) SetBudget(ctx context.Context, r *pb.CreateBudgetRequest) (*pb.Budget, error) {
	b := service.Budget{Category: r.GetBudget().GetCategory(), Limit: r.GetBudget().GetLimit()}
	if err := s.service.SetBudget(ctx, b); err != nil {
		return nil, transportError(err)
	}
	return &pb.Budget{Category: b.Category, Limit: b.Limit}, nil
}
func (s *Server) ListBudgets(ctx context.Context, _ *emptypb.Empty) (*pb.ListBudgetsResponse, error) {
	items, err := s.service.ListBudgets(ctx)
	if err != nil {
		return nil, transportError(err)
	}
	out := &pb.ListBudgetsResponse{}
	for _, b := range items {
		out.Budgets = append(out.Budgets, &pb.Budget{Category: b.Category, Limit: b.Limit})
	}
	return out, nil
}
func (s *Server) GetReportSummary(ctx context.Context, r *pb.ReportSummaryRequest) (*pb.ReportSummaryResponse, error) {
	report, err := s.service.GetReportSummary(ctx, r.GetFrom(), r.GetTo())
	if err != nil {
		return nil, transportError(err)
	}
	out := &pb.ReportSummaryResponse{Totals: map[string]float64{}, Budgets: map[string]float64{}}
	for _, row := range report.Categories {
		out.Totals[row.Category] = row.Total
		out.Budgets[row.Category] = row.Budget
	}
	return out, nil
}
func (s *Server) BulkImport(ctx context.Context, r *pb.BulkImportRequest) (*pb.BulkImportResponse, error) {
	items := make([]service.Transaction, len(r.GetTransactions()))
	for i, tx := range r.GetTransactions() {
		items[i] = transaction(tx)
	}
	result, err := s.service.BulkImport(ctx, items, int(r.GetWorkers()))
	out := &pb.BulkImportResponse{Accepted: result.Accepted, Rejected: result.Rejected, Unprocessed: int64(result.Unprocessed)}
	for _, failure := range result.Errors {
		out.Errors = append(out.Errors, &pb.ImportError{Index: int32(failure.Index), Error: failure.Error})
	}
	if err != nil {
		// Unary gRPC discards the response on error. Attach known partial progress as
		// status details; a local client deadline may still win before these arrive.
		st := status.Convert(transportError(err))
		withDetails, detailErr := st.WithDetails(out)
		if detailErr == nil {
			st = withDetails
		}
		return nil, st.Err()
	}
	return out, nil
}
