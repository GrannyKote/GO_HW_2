package service

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
)

const DefaultImportWorkers = 4
const MaxImportWorkers = 64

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

// BulkImport processes items independently, without rolling back earlier commits.
// A single collector owns the error slice. Counters use atomic operations consistently.
func (s *application) BulkImport(ctx context.Context, items []Transaction, workers int) (ImportSummary, error) {
	summary := ImportSummary{Errors: []ImportError{}, Unprocessed: len(items)}
	if workers < 1 || workers > MaxImportWorkers {
		return summary, ValidationError{Err: fmt.Errorf("workers must be between 1 and %d", MaxImportWorkers)}
	}
	if err := ctx.Err(); err != nil {
		return summary, err
	}
	if len(items) == 0 {
		return summary, nil
	}
	if workers > len(items) {
		workers = len(items)
	}
	type job struct {
		index int
		tx    Transaction
	}
	type result struct {
		index int
		err   error
	}
	jobs := make(chan job)
	results := make(chan result, workers)
	collected := make(chan struct{})
	var accepted, rejected int64
	go func() {
		defer close(collected)
		for item := range results {
			if item.err == nil {
				atomic.AddInt64(&accepted, 1)
			} else {
				atomic.AddInt64(&rejected, 1)
				summary.Errors = append(summary.Errors, ImportError{Index: item.index, Error: item.err.Error()})
			}
		}
	}()
	var pool sync.WaitGroup
	for range workers {
		pool.Add(1)
		go func() {
			defer pool.Done()
			for {
				if ctx.Err() != nil {
					return
				}
				select {
				case <-ctx.Done():
					return
				case item, ok := <-jobs:
					if !ok {
						return
					}
					if ctx.Err() != nil {
						return
					}
					_, err := s.AddTransaction(ctx, item.tx)
					// Always report attempted operations, including their cancellation error.
					// The collector keeps draining even after ctx.Done, so this cannot deadlock.
					results <- result{index: item.index, err: err}
				}
			}
		}()
	}
	// The caller is the producer. Cancellation releases a blocked send immediately.
produce:
	for index, tx := range items {
		if ctx.Err() != nil {
			break
		}
		select {
		case <-ctx.Done():
			break produce
		case jobs <- job{index: index, tx: tx}:
		}
	}
	close(jobs)
	pool.Wait()
	close(results)
	<-collected
	summary.Accepted = atomic.LoadInt64(&accepted)
	summary.Rejected = atomic.LoadInt64(&rejected)
	summary.Unprocessed = len(items) - int(summary.Accepted+summary.Rejected)
	sort.Slice(summary.Errors, func(i, j int) bool { return summary.Errors[i].Index < summary.Errors[j].Index })
	return summary, ctx.Err()
}
