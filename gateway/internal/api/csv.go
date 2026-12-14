package api

import (
	"encoding/csv"
	"fmt"
	ledger "gateway/internal/ledgerclient"
	"io"
	"net/http"
	"strconv"
)

func (h *Handler) ExportCSV(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.ListTransactions(r.Context())
	if err != nil {
		if !writeContextError(w, err) {
			writeError(w, 500, "internal server error")
		}
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="transactions.csv"`)
	writer := csv.NewWriter(w)
	_ = writer.Write([]string{"amount", "category", "description", "date"})
	for _, tx := range items {
		_ = writer.Write([]string{strconv.FormatFloat(tx.Amount, 'f', 2, 64), tx.Category, tx.Description, tx.Date})
	}
	writer.Flush()
}

// ImportCSV accepts raw UTF-8 CSV, not multipart. Structural errors reject the
// request before any write; domain validation failures are reported per row.
func (h *Handler) ImportCSV(w http.ResponseWriter, r *http.Request) {
	reader := csv.NewReader(r.Body)
	header, err := reader.Read()
	if err != nil || len(header) != 4 {
		writeError(w, 400, "CSV header must be amount,category,description,date")
		return
	}
	for i, name := range []string{"amount", "category", "description", "date"} {
		if header[i] != name {
			writeError(w, 400, "CSV header must be amount,category,description,date")
			return
		}
	}
	items := []ledger.Transaction{}
	for line := 2; ; line++ {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			writeError(w, 400, fmt.Sprintf("invalid CSV at line %d", line))
			return
		}
		if len(items) >= 10000 {
			writeError(w, 400, "CSV supports at most 10000 rows")
			return
		}
		amount, err := strconv.ParseFloat(record[0], 64)
		if err != nil {
			writeError(w, 400, fmt.Sprintf("invalid amount at line %d", line))
			return
		}
		items = append(items, ledger.Transaction{Amount: amount, Category: record[1], Description: record[2], Date: record[3]})
	}
	summary, err := h.service.BulkImport(r.Context(), items, ledger.DefaultImportWorkers)
	if err != nil {
		if !writeContextError(w, err) {
			writeError(w, 500, "internal server error")
		}
		return
	}
	writeJSON(w, 200, summary)
}
