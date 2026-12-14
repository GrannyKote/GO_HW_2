package api

import (
	"context"
	"encoding/json"
	"errors"
	ledger "gateway/internal/ledgerclient"
	"io"
	"net/http"
	"strconv"
)

func (h *Handler) BulkTransactions(w http.ResponseWriter, r *http.Request) {
	workers := ledger.DefaultImportWorkers
	if values, ok := r.URL.Query()["workers"]; ok {
		if len(values) != 1 {
			writeError(w, 400, "workers must be specified once")
			return
		}
		value, err := strconv.Atoi(values[0])
		if err != nil || value < 1 || value > ledger.MaxImportWorkers {
			writeError(w, 400, "workers must be between 1 and 64")
			return
		}
		workers = value
	}
	var requests []CreateTransactionRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&requests); err != nil || requests == nil {
		writeError(w, 400, "body must be a JSON array of transactions")
		return
	}
	if len(requests) > 10000 {
		writeError(w, 400, "bulk supports at most 10000 rows")
		return
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		writeError(w, 400, "body must contain a single JSON array")
		return
	}
	items := make([]ledger.Transaction, len(requests))
	for i, request := range requests {
		items[i] = TransactionFromCreateRequest(request)
	}
	summary, err := h.service.BulkImport(r.Context(), items, workers)
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		if summary.Errors == nil {
			writeError(w, http.StatusGatewayTimeout, "request canceled or timed out")
			return
		}
		writeJSON(w, http.StatusGatewayTimeout, struct {
			Error string `json:"error"`
			ledger.ImportSummary
		}{Error: "request canceled or timed out", ImportSummary: summary})
		return
	}
	if err != nil {
		if writeContextError(w, err) {
			return
		}
		var validation ledger.ValidationError
		if errors.As(err, &validation) {
			writeError(w, 400, err.Error())
			return
		}
		writeError(w, 500, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, summary)
}
