package api

import (
	"gateway/openapi"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
)

func NewRouter(h *Handler) http.Handler { return NewRouterWithTimeout(h, DefaultRequestTimeout) }

func NewRouterWithTimeout(h *Handler, timeout time.Duration) http.Handler {
	r := chi.NewRouter()
	r.Get("/", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/docs/", http.StatusFound) })
	r.Get("/docs", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/docs/", http.StatusPermanentRedirect)
	})
	r.Handle("/docs/*", http.StripPrefix("/docs/", openapi.UI()))
	r.Get("/openapi.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(openapi.JSON)
	})
	r.NotFound(func(w http.ResponseWriter, r *http.Request) { writeError(w, 404, "not found") })
	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) { writeError(w, 405, "method not allowed") })
	r.Get("/ping", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("pong"))
	})
	r.Route("/api", func(r chi.Router) {
		r.Post("/transactions", h.CreateTransaction)
		r.Post("/transactions/bulk", h.BulkTransactions)
		r.Get("/transactions", h.ListTransactions)
		r.Get("/transactions/export.csv", h.ExportCSV)
		r.Post("/transactions/import.csv", h.ImportCSV)
		r.Post("/budgets", h.SetBudget)
		r.Get("/budgets", h.ListBudgets)
		r.Get("/reports/summary", h.ReportSummary)
	})
	return LoggingMiddleware(TimeoutMiddleware(timeout)(r))
}
