package handlers

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"go.uber.org/zap"

	"github.com/cyberdocs120/workledger/api/internal/db"
)

// PayrollHandler serves payroll payment history endpoints.
type PayrollHandler struct {
	log  *zap.Logger
	repo db.PayrollRepository
}

func NewPayrollHandler(log *zap.Logger, repo db.PayrollRepository) *PayrollHandler {
	return &PayrollHandler{log: log, repo: repo}
}

// GET /api/v1/contracts/{contractId}/payments
func (h *PayrollHandler) GetHistory(w http.ResponseWriter, r *http.Request) {
	contractID := chi.URLParam(r, "contractId")
	if contractID == "" {
		writeError(w, http.StatusBadRequest, "contractId is required")
		return
	}

	records, err := h.repo.GetPaymentHistory(r.Context(), contractID)
	if err != nil {
		h.log.Error("failed to fetch payment history", zap.Error(err), zap.String("contractId", contractID))
		writeError(w, http.StatusInternalServerError, "failed to fetch payment history")
		return
	}
	if records == nil {
		records = []db.PaymentRecord{}
	}

	writeJSON(w, http.StatusOK, records)
}
