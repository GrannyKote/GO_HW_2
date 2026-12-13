package api

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
)

func NewRouter(h *Handler) http.Handler { return NewRouterWithTimeout(h, DefaultRequestTimeout) }

func NewRouterWithTimeout(h *Handler, timeout time.Duration) http.Handler {
	r := chi.NewRouter()
	r.Route("/api", func(r chi.Router) {
		r.Post("/transactions", h.CreateTransaction)
		r.Post("/transactions/bulk", h.BulkTransactions)
		r.Get("/transactions", h.ListTransactions)
		r.Post("/budgets", h.SetBudget)
		r.Get("/budgets", h.ListBudgets)
		r.Get("/reports/summary", h.ReportSummary)
	})
	return LoggingMiddleware(TimeoutMiddleware(timeout)(r))
}
