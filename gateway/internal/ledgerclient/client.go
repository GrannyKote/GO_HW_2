package ledgerclient

import (
	"context"
	"errors"
	"finance/shared/security"
	pb "gateway/ledger/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/connectivity"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	"math"
	"sort"
)

// Service is the Gateway port, implemented exclusively by a gRPC adapter.
// These transport models keep Gateway independent of the Ledger Go module.
type Service interface {
	AddTransaction(context.Context, Transaction) (Transaction, error)
	ListTransactions(context.Context) ([]Transaction, error)
	SetBudget(context.Context, Budget) error
	ListBudgets(context.Context) ([]Budget, error)
	GetReportSummary(context.Context, string, string) (ReportSummary, error)
	BulkImport(context.Context, []Transaction, int) (ImportSummary, error)
}
type Transaction struct {
	ID                          int
	Amount                      float64
	Category, Description, Date string
}
type Budget struct {
	Category string
	Limit    float64
}
type ReportCategoryRow struct {
	Category      string  `json:"category"`
	Total         float64 `json:"total"`
	Budget        float64 `json:"budget"`
	BudgetPercent float64 `json:"budget_percent"`
}
type ReportSummary struct {
	From       string              `json:"from"`
	To         string              `json:"to"`
	Categories []ReportCategoryRow `json:"categories"`
	GrandTotal float64             `json:"grand_total"`
}
type ImportError struct {
	Index int    `json:"index"`
	Error string `json:"error"`
}
type ImportSummary struct {
	Accepted    int64         `json:"accepted"`
	Rejected    int64         `json:"rejected"`
	Errors      []ImportError `json:"errors"`
	Unprocessed int           `json:"unprocessed"`
}
type ValidationError struct{ Err error }

func (e ValidationError) Error() string { return e.Err.Error() }
func (e ValidationError) Unwrap() error { return e.Err }

var ErrBudgetExceeded = errors.New("budget exceeded")
var ErrUnauthorized = errors.New("unauthorized")
var ErrUnavailable = errors.New("ledger service unavailable")

const DefaultImportWorkers = 4
const MaxImportWorkers = 64

type client struct{ rpc pb.LedgerServiceClient }

// New waits for transport readiness within the supplied startup context.
func New(ctx context.Context, address string) (Service, func(), error) {
	conn, err := grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithUnaryInterceptor(security.ForwardToken))
	if err != nil {
		return nil, nil, err
	}
	conn.Connect()
	for conn.GetState() != connectivity.Ready {
		if err := ctx.Err(); err != nil {
			_ = conn.Close()
			return nil, nil, err
		}
		state := conn.GetState()
		if state == connectivity.Ready {
			break
		}
		if !conn.WaitForStateChange(ctx, state) {
			_ = conn.Close()
			return nil, nil, ctx.Err()
		}
	}
	return &client{rpc: pb.NewLedgerServiceClient(conn)}, func() { _ = conn.Close() }, nil
}
func fromError(err error) error {
	if err == nil {
		return nil
	}
	switch status.Code(err) {
	case codes.InvalidArgument:
		return ValidationError{Err: errors.New(status.Convert(err).Message())}
	case codes.FailedPrecondition, codes.Aborted:
		return ErrBudgetExceeded
	case codes.Canceled:
		return context.Canceled
	case codes.Unauthenticated:
		return ErrUnauthorized
	case codes.Unavailable:
		return ErrUnavailable
	case codes.DeadlineExceeded:
		return context.DeadlineExceeded
	default:
		return errors.New("internal server error")
	}
}
func wireTransaction(tx Transaction) *pb.Transaction {
	return &pb.Transaction{Id: int64(tx.ID), Amount: tx.Amount, Category: tx.Category, Description: tx.Description, Date: tx.Date}
}
func transaction(tx *pb.Transaction) Transaction {
	return Transaction{ID: int(tx.GetId()), Amount: tx.GetAmount(), Category: tx.GetCategory(), Description: tx.GetDescription(), Date: tx.GetDate()}
}
func (c *client) AddTransaction(ctx context.Context, tx Transaction) (Transaction, error) {
	out, err := c.rpc.AddTransaction(ctx, &pb.CreateTransactionRequest{Transaction: wireTransaction(tx)})
	if err != nil {
		return Transaction{}, fromError(err)
	}
	return transaction(out), nil
}
func (c *client) ListTransactions(ctx context.Context) ([]Transaction, error) {
	out, err := c.rpc.ListTransactions(ctx, &emptypb.Empty{})
	if err != nil {
		return nil, fromError(err)
	}
	items := make([]Transaction, 0, len(out.GetTransactions()))
	for _, tx := range out.GetTransactions() {
		items = append(items, transaction(tx))
	}
	return items, nil
}
func (c *client) SetBudget(ctx context.Context, b Budget) error {
	_, err := c.rpc.SetBudget(ctx, &pb.CreateBudgetRequest{Budget: &pb.Budget{Category: b.Category, Limit: b.Limit}})
	return fromError(err)
}
func (c *client) ListBudgets(ctx context.Context) ([]Budget, error) {
	out, err := c.rpc.ListBudgets(ctx, &emptypb.Empty{})
	if err != nil {
		return nil, fromError(err)
	}
	items := make([]Budget, 0, len(out.GetBudgets()))
	for _, b := range out.GetBudgets() {
		items = append(items, Budget{Category: b.GetCategory(), Limit: b.GetLimit()})
	}
	return items, nil
}
func (c *client) GetReportSummary(ctx context.Context, from, to string) (ReportSummary, error) {
	out, err := c.rpc.GetReportSummary(ctx, &pb.ReportSummaryRequest{From: from, To: to})
	if err != nil {
		return ReportSummary{}, fromError(err)
	}
	summary := ReportSummary{From: from, To: to, Categories: []ReportCategoryRow{}}
	categories := make([]string, 0, len(out.GetTotals()))
	for category := range out.GetTotals() {
		categories = append(categories, category)
	}
	sort.Strings(categories)
	var grandCents int64
	for _, category := range categories {
		total := out.Totals[category]
		row := ReportCategoryRow{Category: category, Total: total, Budget: out.Budgets[category]}
		if row.Budget > 0 {
			row.BudgetPercent = math.Round(total/row.Budget*10000) / 100
		}
		summary.Categories = append(summary.Categories, row)
		grandCents += int64(math.Round(total * 100))
	}
	summary.GrandTotal = float64(grandCents) / 100
	return summary, nil
}
func importSummary(out *pb.BulkImportResponse) ImportSummary {
	summary := ImportSummary{Accepted: out.GetAccepted(), Rejected: out.GetRejected(), Unprocessed: int(out.GetUnprocessed()), Errors: []ImportError{}}
	for _, failure := range out.GetErrors() {
		summary.Errors = append(summary.Errors, ImportError{Index: int(failure.GetIndex()), Error: failure.GetError()})
	}
	return summary
}
func (c *client) BulkImport(ctx context.Context, items []Transaction, workers int) (ImportSummary, error) {
	request := &pb.BulkImportRequest{Workers: int32(workers)}
	for _, tx := range items {
		request.Transactions = append(request.Transactions, wireTransaction(tx))
	}
	out, err := c.rpc.BulkImport(ctx, request)
	if err != nil {
		for _, detail := range status.Convert(err).Details() {
			if partial, ok := detail.(*pb.BulkImportResponse); ok {
				return importSummary(partial), fromError(err)
			}
		}
		// nil Errors means the transport did not deliver a reliable partial summary.
		return ImportSummary{}, fromError(err)
	}
	return importSummary(out), nil
}
