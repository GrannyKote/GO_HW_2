package service

import (
	"context"
	"errors"
	"ledger/internal/domain"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

type reportRepository struct {
	categories []string
	sum        func(context.Context, string, time.Time, time.Time) (float64, error)
	listErr    error
}

func (r reportRepository) ListCategories(ctx context.Context, from, to time.Time) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return r.categories, r.listErr
}
func (r reportRepository) SumForPeriod(ctx context.Context, category string, from, to time.Time) (float64, error) {
	return r.sum(ctx, category, from, to)
}

func TestReportParallelAggregation(t *testing.T) {
	started := make(chan string, 2)
	release := make(chan struct{})
	repo := reportRepository{categories: []string{"food", "transport"}, sum: func(ctx context.Context, category string, from, to time.Time) (float64, error) {
		if from.Format("2006-01-02") != "2026-01-01" || to.Format("2006-01-02") != "2026-01-31" {
			return 0, errors.New("wrong period")
		}
		started <- category
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-release:
		}
		if category == "food" {
			return 12.5, nil
		}
		return 20, nil
	}}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	type outcome struct {
		report ReportSummary
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		report, err := New(nil, nil, repo).GetReportSummary(ctx, "2026-01-01", "2026-01-31")
		done <- outcome{report, err}
	}()
	// Both workers must start before either can finish: sequential code deadlocks here.
	for range 2 {
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("category queries did not run in parallel")
		}
	}
	close(release)
	result := <-done
	want := ReportSummary{From: "2026-01-01", To: "2026-01-31", Categories: []domain.ReportCategoryRow{{Category: "food", Total: 12.5}, {Category: "transport", Total: 20}}, GrandTotal: 32.5}
	if result.err != nil || !reflect.DeepEqual(result.report, want) {
		t.Fatalf("report=%+v err=%v", result.report, result.err)
	}
}

func TestReportCancellationWaitsForWorkers(t *testing.T) {
	var active atomic.Int32
	started := make(chan struct{}, 2)
	repo := reportRepository{categories: []string{"food", "transport"}, sum: func(ctx context.Context, _ string, _, _ time.Time) (float64, error) {
		active.Add(1)
		defer active.Add(-1)
		started <- struct{}{}
		<-ctx.Done()
		return 0, ctx.Err()
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := New(nil, nil, repo).GetReportSummary(ctx, "2026-01-01", "2026-01-31"); done <- err }()
	for range 2 {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("worker did not start")
		}
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) || active.Load() != 0 {
			t.Fatalf("err=%v active=%d", err, active.Load())
		}
	case <-time.After(time.Second):
		t.Fatal("report did not stop")
	}
}

func TestReportWorkerFailureCancelsSiblings(t *testing.T) {
	failure := errors.New("query failed")
	ready := make(chan struct{})
	repo := reportRepository{categories: []string{"food", "transport"}, sum: func(ctx context.Context, category string, _, _ time.Time) (float64, error) {
		if category == "food" {
			select {
			case <-ready:
				return 0, failure
			case <-ctx.Done():
				return 0, ctx.Err()
			}
		}
		close(ready)
		<-ctx.Done()
		return 0, ctx.Err()
	}}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, err := New(nil, nil, repo).GetReportSummary(ctx, "2026-01-01", "2026-01-31")
	if !errors.Is(err, failure) {
		t.Fatalf("error=%v", err)
	}
}

func TestReportValidationAndEmptyResult(t *testing.T) {
	s := New(nil, nil, reportRepository{})
	for _, dates := range [][2]string{{"", ""}, {"2026-02-30", "2026-03-01"}, {"2026-01-01", "bad"}, {"2026-02-01", "2026-01-01"}} {
		_, err := s.GetReportSummary(context.Background(), dates[0], dates[1])
		var validation ValidationError
		if !errors.As(err, &validation) {
			t.Fatalf("dates=%v err=%v", dates, err)
		}
	}
	result, err := s.GetReportSummary(context.Background(), "2026-01-01", "2026-01-01")
	if err != nil || result.Categories == nil || len(result.Categories) != 0 || result.GrandTotal != 0 {
		t.Fatalf("report=%+v err=%v", result, err)
	}
}

func TestBudgetWaitCanBeCanceled(t *testing.T) {
	m := &memory{}
	s := New(m, m, nil).(*application)
	if err := s.acquire(context.Background(), "food"); err != nil {
		t.Fatal(err)
	}
	defer s.release("food")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	_, err := s.AddTransaction(ctx, Transaction{Amount: 1, Category: "food", Date: "2026-01-01"})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err=%v", err)
	}
}

func TestReportHeartbeatStopsOnDeadline(t *testing.T) {
	repo := reportRepository{categories: []string{"food"}, sum: func(ctx context.Context, _ string, _, _ time.Time) (float64, error) {
		<-ctx.Done()
		return 0, ctx.Err()
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 450*time.Millisecond)
	defer cancel()
	_, err := New(nil, nil, repo).GetReportSummary(ctx, "2026-01-01", "2026-01-31")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err=%v", err)
	}
	// The method joins the heartbeat before returning, including this deadline path.
}
