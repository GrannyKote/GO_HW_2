package api

import (
	"context"
	"errors"
	"net/http"

	ledger "gateway/internal/ledgerclient"
)

type Handler struct{ service ledger.Service }

func NewHandler(s ledger.Service) *Handler {
	return &Handler{service: s}
}

func (h *Handler) CreateTransaction(w http.ResponseWriter, r *http.Request) {
	var req CreateTransactionRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	tx := TransactionFromCreateRequest(req)

	created, err := h.service.AddTransaction(r.Context(), tx)
	if err != nil {
		if writeContextError(w, err) {
			return
		}
		var validation ledger.ValidationError
		if errors.As(err, &validation) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if errors.Is(err, ledger.ErrBudgetExceeded) {
			writeError(w, http.StatusConflict, "budget exceeded")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	writeJSON(w, http.StatusCreated, ToTransactionResponse(created))
}

func (h *Handler) ListTransactions(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.ListTransactions(r.Context())
	if err != nil {
		if writeContextError(w, err) {
			return
		}
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	out := make([]TransactionResponse, 0, len(items))
	for _, tx := range items {
		out = append(out, ToTransactionResponse(tx))
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) SetBudget(w http.ResponseWriter, r *http.Request) {
	var req CreateBudgetRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	b := BudgetFromCreateRequest(req)

	if err := h.service.SetBudget(r.Context(), b); err != nil {
		if writeContextError(w, err) {
			return
		}
		var validation ledger.ValidationError
		if errors.As(err, &validation) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	writeJSON(w, http.StatusCreated, ToBudgetResponse(b))
}

func (h *Handler) ListBudgets(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.ListBudgets(r.Context())
	if err != nil {
		if writeContextError(w, err) {
			return
		}
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	out := make([]BudgetResponse, 0, len(items))
	for _, b := range items {
		out = append(out, ToBudgetResponse(b))
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) ReportSummary(w http.ResponseWriter, r *http.Request) {
	from := r.URL.Query().Get("from")
	to := r.URL.Query().Get("to")

	summary, err := h.service.GetReportSummary(r.Context(), from, to)
	if err != nil {
		if writeContextError(w, err) {
			return
		}
		var validation ledger.ValidationError
		if errors.As(err, &validation) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

func writeContextError(w http.ResponseWriter, err error) bool {
	if errors.Is(err, ledger.ErrUnavailable) {
		writeError(w, 503, "ledger service unavailable")
		return true
	}
	if errors.Is(err, ledger.ErrUnauthorized) {
		writeError(w, 401, "valid bearer token required")
		return true
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		writeError(w, http.StatusGatewayTimeout, "request canceled or timed out")
		return true
	}
	return false
}
