// Package service exposes the Ledger application contract to other modules.
package service

import "ledger/internal/service"

type Service = service.Service
type Transaction = service.Transaction
type Budget = service.Budget
type ReportSummary = service.ReportSummary
type ValidationError = service.ValidationError

var ErrBudgetExceeded = service.ErrBudgetExceeded

type ImportSummary = service.ImportSummary
type ImportError = service.ImportError

const DefaultImportWorkers = service.DefaultImportWorkers
const MaxImportWorkers = service.MaxImportWorkers
