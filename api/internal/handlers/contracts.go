package handlers

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"
	"go.uber.org/zap"

	"github.com/cyberdocs120/workledger/api/internal/models"
	"github.com/cyberdocs120/workledger/api/internal/stellar"
	"github.com/cyberdocs120/workledger/api/internal/ipfs"
	"github.com/cyberdocs120/workledger/api/internal/fraud"
	"github.com/cyberdocs120/workledger/api/internal/db"
)

// ContractHandler handles all labour contract endpoints.
type ContractHandler struct {
	log     *zap.Logger
	stellar stellar.Client
	ipfs    ipfs.Client
	fraud   fraud.Scorer
	repo    db.ContractRepository
}

func NewContractHandler(
	log *zap.Logger,
	stellar stellar.Client,
	ipfs ipfs.Client,
	fraud fraud.Scorer,
	repo db.ContractRepository,
) *ContractHandler {
	return &ContractHandler{log: log, stellar: stellar, ipfs: ipfs, fraud: fraud, repo: repo}
}

// POST /api/v1/contracts
// Employer submits a new labour contract.
// The contract PDF must already be uploaded to IPFS (use POST /api/v1/ipfs/upload first).
func (h *ContractHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req models.CreateContractRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if errMsg := validateCreateContractRequest(&req); errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}

	// Convert USDC to stroops for on-chain storage
	salaryStroops := int64(req.MonthlySalaryUSDC * 10_000_000)

	// Run ML fraud scoring before committing on-chain.
	// A high fraud score does NOT block the contract — it flags it for review.
	scoreResult, err := h.fraud.ScoreContract(r.Context(), fraud.ContractScoreInput{
		EmployerAddress:    req.EmployerAddress,
		JobCategory:        string(req.JobCategory),
		DestinationCountry: req.DestinationCountry,
		MonthlySalaryUSDC:  req.MonthlySalaryUSDC,
		DurationMonths:     req.DurationMonths,
	})
	if err != nil {
		h.log.Warn("fraud scoring failed, proceeding without score", zap.Error(err))
	}

	// Commit contract to Soroban ContractRegistry
	txHash, contractID, err := h.stellar.CommitContract(r.Context(), stellar.CommitContractParams{
		EmployerAddress:      req.EmployerAddress,
		WorkerIDHash:         req.WorkerIDHash,
		TermsCID:             req.TermsCID,
		TermsHash:            req.TermsHash,
		JobCategory:          string(req.JobCategory),
		DestinationCountry:   req.DestinationCountry,
		MonthlySalaryStroops: salaryStroops,
		DurationMonths:       req.DurationMonths,
	})
	if err != nil {
		h.log.Error("failed to commit contract on-chain", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "failed to commit contract on-chain")
		return
	}

	// Persist off-chain mirror
	contract := models.LabourContract{
		ContractID:           contractID,
		EmployerAddress:      req.EmployerAddress,
		WorkerIDHash:         req.WorkerIDHash,
		TermsCID:             req.TermsCID,
		TermsHash:            req.TermsHash,
		JobCategory:          req.JobCategory,
		DestinationCountry:   req.DestinationCountry,
		MonthlySalaryStroops: salaryStroops,
		DurationMonths:       req.DurationMonths,
		Status:               models.StatusPendingWorkerAck,
		StellarTxHash:        txHash,
	}

	if scoreResult != nil {
		contract.FraudScore = &scoreResult.Score
		contract.FraudFlags = scoreResult.Flags
	}

	if err := h.repo.Save(r.Context(), &contract); err != nil {
		h.log.Error("failed to save contract to db", zap.Error(err))
		// Contract is on-chain already — log and continue; the event streamer will sync later
	}

	h.log.Info("contract committed",
		zap.String("contractId", contractID),
		zap.String("employer", req.EmployerAddress),
		zap.String("txHash", txHash),
	)

	writeJSON(w, http.StatusCreated, map[string]any{
		"contractId":    contractID,
		"stellarTxHash": txHash,
		"status":        models.StatusPendingWorkerAck,
		"fraudScore":    scoreResult,
	})
}

// POST /api/v1/contracts/prepare
// Builds and simulates a ContractRegistry.commit_contract transaction for
// browser-wallet signing (Varial / Freighter / MetaMask).
func (h *ContractHandler) PrepareCreate(w http.ResponseWriter, r *http.Request) {
	var req models.CreateContractRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if errMsg := validateCreateContractRequest(&req); errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}

	salaryStroops := int64(req.MonthlySalaryUSDC * 10_000_000)
	unsignedXDR, contractID, err := h.stellar.PrepareCommitContractTx(r.Context(), stellar.CommitContractParams{
		EmployerAddress:      req.EmployerAddress,
		WorkerIDHash:         req.WorkerIDHash,
		TermsCID:             req.TermsCID,
		TermsHash:            req.TermsHash,
		JobCategory:          string(req.JobCategory),
		DestinationCountry:   req.DestinationCountry,
		Currency:             req.Currency,
		MonthlySalaryStroops: salaryStroops,
		DurationMonths:       req.DurationMonths,
	})
	if err != nil {
		h.log.Error("failed to prepare contract tx", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "failed to prepare contract transaction")
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"contractId":  contractID,
		"unsignedXdr": unsignedXDR,
	})
}

// POST /api/v1/contracts/submit-signed
// Submits a browser-wallet signed XDR transaction to Soroban RPC.
func (h *ContractHandler) SubmitSigned(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SignedXDR string `json:"signedXdr"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.SignedXDR == "" {
		writeError(w, http.StatusBadRequest, "signedXdr is required")
		return
	}

	txHash, err := h.stellar.SubmitSignedTx(r.Context(), body.SignedXDR)
	if err != nil {
		h.log.Error("failed to submit signed tx", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "failed to submit signed transaction")
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"stellarTxHash": txHash,
	})
}

// GET /api/v1/contracts/{contractId}
// Returns the full contract detail (employer and regulator view).
func (h *ContractHandler) Get(w http.ResponseWriter, r *http.Request) {
	contractID := chi.URLParam(r, "contractId")

	contract, err := h.repo.FindByID(r.Context(), contractID)
	if err != nil {
		writeError(w, http.StatusNotFound, "contract not found")
		return
	}

	writeJSON(w, http.StatusOK, contract)
}

// GET /api/v1/contracts/{contractId}/verify
// Worker-facing endpoint. Verifies the on-chain commitment matches the IPFS document.
// Called when a worker scans the QR code on their paper contract.
func (h *ContractHandler) Verify(w http.ResponseWriter, r *http.Request) {
	contractID := chi.URLParam(r, "contractId")

	contract, err := h.repo.FindByID(r.Context(), contractID)
	if err != nil {
		writeError(w, http.StatusNotFound, "contract not found")
		return
	}

	// Verify IPFS document hash matches the on-chain terms_hash
	var isIntact bool
	if h.ipfs != nil {
		var verifyErr error
		isIntact, verifyErr = h.ipfs.VerifyDocumentHash(r.Context(), contract.TermsCID, contract.TermsHash)
		if verifyErr != nil {
			h.log.Warn("IPFS verification failed", zap.Error(verifyErr), zap.String("cid", contract.TermsCID))
			isIntact = false
		}
	}

	resp := models.ContractVerifyResponse{
		ContractID:         contractID,
		Status:             contract.Status,
		IsIntact:           isIntact,
		JobCategory:        contract.JobCategory,
		DestinationCountry: contract.DestinationCountry,
		MonthlySalaryUSDC:  float64(contract.MonthlySalaryStroops) / 10_000_000,
		DurationMonths:     contract.DurationMonths,
		CommittedAt:        contract.CommittedAt,
		AcknowledgedAt:     contract.AcknowledgedAt,
		TermsURL:           fmt.Sprintf("https://ipfs.io/ipfs/%s", contract.TermsCID),
	}

	writeJSON(w, http.StatusOK, resp)
}

// POST /api/v1/contracts/{contractId}/acknowledge
// Called by the backend after the worker confirms the QR scan and PIN signature.
// If workerPubKey and workerPinSignature (base64) are provided, submits them
// on-chain via WorkerAcknowledgeSigned for Soroban ed25519_verify.
func (h *ContractHandler) Acknowledge(w http.ResponseWriter, r *http.Request) {
	contractID := chi.URLParam(r, "contractId")

	var body struct {
		WorkerPubKey       string `json:"workerPubKey,omitempty"`
		WorkerPINSignature string `json:"workerPinSignature,omitempty"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}

	var txHash string
	var err error
	if body.WorkerPubKey != "" && body.WorkerPINSignature != "" {
		pubKey, decErr1 := base64.StdEncoding.DecodeString(body.WorkerPubKey)
		sig, decErr2 := base64.StdEncoding.DecodeString(body.WorkerPINSignature)
		if decErr1 != nil || decErr2 != nil {
			writeError(w, http.StatusBadRequest, "invalid base64 workerPubKey or workerPinSignature")
			return
		}
		txHash, err = h.stellar.WorkerAcknowledgeSigned(r.Context(), contractID, pubKey, sig)
	} else {
		txHash, err = h.stellar.WorkerAcknowledge(r.Context(), contractID)
	}
	if err != nil {
		h.log.Error("failed to acknowledge contract on-chain", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "failed to acknowledge contract")
		return
	}

	if err := h.repo.UpdateStatus(r.Context(), contractID, string(models.StatusActive)); err != nil {
		h.log.Error("failed to update contract status in db", zap.Error(err))
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"contractId":    contractID,
		"status":        string(models.StatusActive),
		"stellarTxHash": txHash,
	})
}

// GET /api/v1/employers/{address}/contracts
// Returns all contracts for an employer (paginated).
func (h *ContractHandler) ListByEmployer(w http.ResponseWriter, r *http.Request) {
	address := chi.URLParam(r, "address")
	contracts, err := h.repo.FindByEmployer(r.Context(), address)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to fetch contracts")
		return
	}
	if contracts == nil {
		contracts = []*models.LabourContract{}
	}
	writeJSON(w, http.StatusOK, contracts)
}

func validateCreateContractRequest(req *models.CreateContractRequest) string {
	if req.EmployerAddress == "" {
		return "employerAddress is required"
	}
	if !isValidSHA256Hex(req.WorkerIDHash) {
		return "workerIdHash must be a 64-char hex SHA-256 hash"
	}
	if req.TermsCID == "" {
		return "termsCid is required"
	}
	if !isValidSHA256Hex(req.TermsHash) {
		return "termsHash must be a 64-char hex SHA-256 hash"
	}
	if !isValidJobCategory(req.JobCategory) {
		return "invalid jobCategory"
	}
	if len(req.DestinationCountry) != 2 {
		return "destinationCountry must be a 2-letter ISO code"
	}
	if req.MonthlySalaryUSDC <= 0 {
		return "monthlySalaryUsdc must be greater than 0"
	}
	if req.DurationMonths < 1 || req.DurationMonths > 60 {
		return "durationMonths must be between 1 and 60"
	}
	return ""
}

func isValidJobCategory(c models.JobCategory) bool {
	switch c {
	case models.JobDomesticWork, models.JobConstruction, models.JobAgriculture,
		models.JobHealthcare, models.JobManufacturing, models.JobHospitality,
		models.JobTransport, models.JobOther:
		return true
	}
	return false
}
