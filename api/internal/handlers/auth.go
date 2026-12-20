package handlers

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"time"

	"go.uber.org/zap"

	"github.com/cyberdocs120/workledger/api/internal/auth"
	"github.com/cyberdocs120/workledger/api/internal/db"
)

const (
	workerTokenTTL      = 24 * time.Hour
	authTimestampWindow = 5 * time.Minute
)

// AuthHandler handles worker device onboarding and PIN-signature JWT issuance.
type AuthHandler struct {
	log       *zap.Logger
	devices   db.WorkerDeviceRepository
	jwtSecret string
}

func NewAuthHandler(log *zap.Logger, devices db.WorkerDeviceRepository, jwtSecret string) *AuthHandler {
	return &AuthHandler{log: log, devices: devices, jwtSecret: jwtSecret}
}

// POST /api/v1/auth/worker/register
// Registers a worker's PIN-derived Ed25519 public key during onboarding.
func (h *AuthHandler) RegisterWorker(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkerIDHash    string `json:"workerIdHash"`
		PublicKeyBase64 string `json:"publicKeyBase64"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if !isValidSHA256Hex(req.WorkerIDHash) {
		writeError(w, http.StatusBadRequest, "workerIdHash must be a 64-char hex SHA-256 hash")
		return
	}
	if _, err := auth.ValidatePublicKeyBase64(req.PublicKeyBase64); err != nil {
		writeError(w, http.StatusBadRequest, "invalid Ed25519 publicKeyBase64")
		return
	}

	if err := h.devices.Register(r.Context(), req.WorkerIDHash, req.PublicKeyBase64); err != nil {
		h.log.Error("failed to register worker device", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "failed to register worker device")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]string{
		"workerIdHash": req.WorkerIDHash,
		"status":       "registered",
	})
}

// POST /api/v1/auth/worker/token
// Verifies a worker's PIN-derived Ed25519 signature over "auth:<workerIdHash>:<timestamp>"
// and issues a short-lived worker JWT.
func (h *AuthHandler) IssueWorkerToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkerIDHash string `json:"workerIdHash"`
		Timestamp    int64  `json:"timestamp"`
		Signature    string `json:"signature"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if !isValidSHA256Hex(req.WorkerIDHash) || req.Signature == "" {
		writeError(w, http.StatusBadRequest, "workerIdHash and signature are required")
		return
	}

	delta := math.Abs(float64(time.Now().UTC().Unix() - req.Timestamp))
	if delta > authTimestampWindow.Seconds() {
		writeError(w, http.StatusUnauthorized, "auth timestamp expired")
		return
	}

	pubKey, err := h.devices.FindPublicKey(r.Context(), req.WorkerIDHash)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "worker device not registered")
		return
	}

	payload := fmt.Sprintf("auth:%s:%d", req.WorkerIDHash, req.Timestamp)
	ok, err := auth.VerifyWorkerSignature(pubKey, payload, req.Signature)
	if err != nil || !ok {
		writeError(w, http.StatusUnauthorized, "invalid worker signature")
		return
	}

	_ = h.devices.TouchLastSeen(r.Context(), req.WorkerIDHash)

	token, err := auth.IssueWorkerJWT(h.jwtSecret, req.WorkerIDHash, workerTokenTTL)
	if err != nil {
		h.log.Error("failed to issue worker JWT", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "failed to issue token")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"token":     token,
		"expiresIn": int(workerTokenTTL.Seconds()),
	})
}

func isValidSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}
