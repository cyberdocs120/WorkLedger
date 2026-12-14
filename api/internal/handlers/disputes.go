package handlers

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"go.uber.org/zap"

	"github.com/cyberdocs120/workledger/api/internal/models"
	"github.com/cyberdocs120/workledger/api/internal/stellar"
	"github.com/cyberdocs120/workledger/api/internal/db"
)

// DisputeHandler handles dispute lifecycle endpoints.
type DisputeHandler struct {
	log     *zap.Logger
	stellar stellar.Client
	repo    db.DisputeRepository
}

func NewDisputeHandler(log *zap.Logger, stellar stellar.Client, repo db.DisputeRepository) *DisputeHandler {
	return &DisputeHandler{log: log, stellar: stellar, repo: repo}
}

// POST /api/v1/disputes
// Worker raises a dispute. The evidence package must already be on IPFS.
// The workerPinSignature proves the worker authorised the submission.
func (h *DisputeHandler) Raise(w http.ResponseWriter, r *http.Request) {
	var req models.RaiseDisputeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	// Validate worker PIN signature against worker_id_hash + contract_id
	// In production: Ed25519.Verify(payload, sig, derivedPublicKey)
	// derivedPublicKey = Ed25519PublicKey(SHA-256(worker_id_hash + pin))
	// Stubbed here — real implementation in internal/auth/worker_signer.go
	if req.WorkerPINSignature == "" {
		writeError(w, http.StatusUnauthorized, "missing worker signature")
		return
	}

	amountStroops := int64(req.AmountClaimedUSDC * 10_000_000)

	// Commit to Soroban DisputeRegistry
	txHash, disputeID, err := h.stellar.RaiseDispute(r.Context(), stellar.RaiseDisputeParams{
		ContractID:           req.ContractID,
		WorkerIDHash:         req.WorkerIDHash,
		ClaimType:            string(req.ClaimType),
		AmountClaimedStroops: amountStroops,
		EvidenceCID:          req.EvidenceCID,
		EvidenceHash:         req.EvidenceHash,
	})
	if err != nil {
		h.log.Error("failed to raise dispute on-chain", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "failed to raise dispute on-chain")
		return
	}

	dispute := models.Dispute{
		DisputeID:            disputeID,
		ContractID:           req.ContractID,
		WorkerIDHash:         req.WorkerIDHash,
		ClaimType:            req.ClaimType,
		AmountClaimedStroops: amountStroops,
		EvidenceCID:          req.EvidenceCID,
		EvidenceHash:         req.EvidenceHash,
		Status:               models.DisputeOpen,
		StellarTxHash:        txHash,
	}

	if err := h.repo.Save(r.Context(), &dispute); err != nil {
		h.log.Error("failed to save dispute to db", zap.Error(err))
	}

	h.log.Info("dispute raised",
		zap.String("disputeId", disputeID),
		zap.String("contractId", req.ContractID),
		zap.String("claim", string(req.ClaimType)),
	)

	writeJSON(w, http.StatusCreated, map[string]string{
		"disputeId":     disputeID,
		"stellarTxHash": txHash,
		"status":        string(models.DisputeOpen),
	})
}

// GET /api/v1/disputes/{disputeId}
func (h *DisputeHandler) Get(w http.ResponseWriter, r *http.Request) {
	disputeID := chi.URLParam(r, "disputeId")
	dispute, err := h.repo.FindByID(r.Context(), disputeID)
	if err != nil {
		writeError(w, http.StatusNotFound, "dispute not found")
		return
	}
	writeJSON(w, http.StatusOK, dispute)
}

// GET /api/v1/contracts/{contractId}/disputes
func (h *DisputeHandler) ListByContract(w http.ResponseWriter, r *http.Request) {
	contractID := chi.URLParam(r, "contractId")
	disputes, err := h.repo.FindByContract(r.Context(), contractID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to fetch disputes")
		return
	}
	writeJSON(w, http.StatusOK, disputes)
}

// PATCH /api/v1/disputes/{disputeId}/status
// Admin / regulator updates dispute status.
func (h *DisputeHandler) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	disputeID := chi.URLParam(r, "disputeId")

	var body struct {
		Status        models.DisputeStatus `json:"status"`
		ResolutionCID *string              `json:"resolutionCid,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	txHash, err := h.stellar.UpdateDisputeStatus(r.Context(), disputeID, string(body.Status), body.ResolutionCID)
	if err != nil {
		h.log.Error("failed to update dispute on-chain", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "failed to update dispute on-chain")
		return
	}

	if err := h.repo.UpdateStatus(r.Context(), disputeID, string(body.Status)); err != nil {
		h.log.Error("failed to update dispute in db", zap.Error(err))
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"disputeId":     disputeID,
		"status":        string(body.Status),
		"stellarTxHash": txHash,
	})
}
