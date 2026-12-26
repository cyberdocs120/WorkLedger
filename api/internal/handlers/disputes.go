package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"
	"go.uber.org/zap"

	"github.com/cyberdocs120/workledger/api/internal/auth"
	"github.com/cyberdocs120/workledger/api/internal/db"
	"github.com/cyberdocs120/workledger/api/internal/models"
	"github.com/cyberdocs120/workledger/api/internal/stellar"
)

// DisputeHandler handles dispute lifecycle endpoints.
type DisputeHandler struct {
	log       *zap.Logger
	stellar   stellar.Client
	repo      db.DisputeRepository
	devices   db.WorkerDeviceRepository
	contracts db.ContractRepository
}

func (h *DisputeHandler) WithContractRepo(contracts db.ContractRepository) *DisputeHandler {
	h.contracts = contracts
	return h
}

func NewDisputeHandler(
	log *zap.Logger,
	stellar stellar.Client,
	repo db.DisputeRepository,
	devices ...db.WorkerDeviceRepository,
) *DisputeHandler {
	var devRepo db.WorkerDeviceRepository
	if len(devices) > 0 {
		devRepo = devices[0]
	}
	return &DisputeHandler{log: log, stellar: stellar, repo: repo, devices: devRepo}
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
	if errMsg := validateRaiseDisputeRequest(&req); errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}

	// Verify worker PIN-derived Ed25519 signature against registered device key
	if h.devices != nil {
		pubKey, err := h.devices.FindPublicKey(r.Context(), req.WorkerIDHash)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "worker device not registered")
			return
		}
		payload := fmt.Sprintf("%s:%s:%s", req.ContractID, req.WorkerIDHash, req.EvidenceHash)
		ok, err := auth.VerifyWorkerSignature(pubKey, payload, req.WorkerPINSignature)
		if err != nil || !ok {
			writeError(w, http.StatusUnauthorized, "invalid worker signature")
			return
		}
	}

	amountStroops := int64(req.AmountClaimedUSDC * 10_000_000)

	employerAddr := ""
	if h.contracts != nil {
		if c, findErr := h.contracts.FindByID(r.Context(), req.ContractID); findErr == nil && c != nil {
			employerAddr = c.EmployerAddress
		}
	}

	// Commit to Soroban DisputeRegistry
	txHash, disputeID, err := h.stellar.RaiseDispute(r.Context(), stellar.RaiseDisputeParams{
		ContractID:           req.ContractID,
		EmployerAddress:      employerAddr,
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
	if !isValidDisputeStatus(body.Status) {
		writeError(w, http.StatusBadRequest, "invalid dispute status")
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

func validateRaiseDisputeRequest(req *models.RaiseDisputeRequest) string {
	if req.ContractID == "" {
		return "contractId is required"
	}
	if !isValidSHA256Hex(req.WorkerIDHash) {
		return "workerIdHash must be a 64-char hex SHA-256 hash"
	}
	if !isValidClaimType(req.ClaimType) {
		return "invalid claimType"
	}
	if req.AmountClaimedUSDC < 0 {
		return "amountClaimedUsdc must be non-negative"
	}
	if req.EvidenceCID == "" {
		return "evidenceCid is required"
	}
	if !isValidSHA256Hex(req.EvidenceHash) {
		return "evidenceHash must be a 64-char hex SHA-256 hash"
	}
	if req.WorkerPINSignature == "" {
		return "workerPinSignature is required"
	}
	return ""
}

func isValidClaimType(c models.ClaimType) bool {
	switch c {
	case models.ClaimWageTheft, models.ClaimContractSubstitution,
		models.ClaimEarlyTerminationWithoutPay, models.ClaimHarassmentOrAbuse,
		models.ClaimPassportConfiscation, models.ClaimIllegalDeductions, models.ClaimOther:
		return true
	}
	return false
}

func isValidDisputeStatus(s models.DisputeStatus) bool {
	switch s {
	case models.DisputeOpen, models.DisputeUnderReview,
		models.DisputeResolvedWorkerFavour, models.DisputeResolvedEmployerFavour,
		models.DisputeResolvedSettled, models.DisputeEscalatedToRegulator,
		models.DisputeWithdrawn:
		return true
	}
	return false
}
