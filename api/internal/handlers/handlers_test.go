package handlers

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"go.uber.org/zap"

	"github.com/cyberdocs120/workledger/api/internal/db"
	"github.com/cyberdocs120/workledger/api/internal/fraud"
	"github.com/cyberdocs120/workledger/api/internal/models"
	"github.com/cyberdocs120/workledger/api/internal/stellar"
)

// ── Mocks ─────────────────────────────────────────────────────────────────────

type mockStellar struct{}

func (m *mockStellar) CommitContract(_ context.Context, _ stellar.CommitContractParams) (string, string, error) {
	return "tx_commit_1", "contract_1", nil
}
func (m *mockStellar) PrepareCommitContractTx(_ context.Context, _ stellar.CommitContractParams) (string, string, error) {
	return "AAAA_unsigned_xdr", "contract_1", nil
}
func (m *mockStellar) SubmitSignedTx(_ context.Context, _ string) (string, error) {
	return "tx_signed_1", nil
}
func (m *mockStellar) WorkerAcknowledge(_ context.Context, _ string) (string, error) {
	return "tx_ack_1", nil
}
func (m *mockStellar) WorkerAcknowledgeSigned(_ context.Context, _ string, _, _ []byte) (string, error) {
	return "tx_ack_signed_1", nil
}
func (m *mockStellar) RecordPayment(_ context.Context, _ stellar.RecordPaymentParams) (string, error) {
	return "tx_pay_1", nil
}
func (m *mockStellar) RecordMissedPayment(_ context.Context, _ stellar.MissedPaymentParams) (string, error) {
	return "tx_miss_1", nil
}
func (m *mockStellar) RaiseDispute(_ context.Context, _ stellar.RaiseDisputeParams) (string, string, error) {
	return "tx_dispute_1", "dispute_1", nil
}
func (m *mockStellar) UpdateDisputeStatus(_ context.Context, _, _ string, _ *string) (string, error) {
	return "tx_status_1", nil
}
func (m *mockStellar) GetContractOnChain(_ context.Context, _ string) (*stellar.OnChainContract, error) {
	return nil, nil
}

type mockIPFS struct{ intact bool }

func (m *mockIPFS) Upload(_ context.Context, _ string, _ io.Reader) (string, error) {
	return "bafytest", nil
}
func (m *mockIPFS) VerifyDocumentHash(_ context.Context, _, _ string) (bool, error) {
	return m.intact, nil
}
func (m *mockIPFS) GatewayURL(cid string) string { return "https://ipfs.io/ipfs/" + cid }

type mockScorer struct{ fail bool }

func (m *mockScorer) ScoreContract(_ context.Context, _ fraud.ContractScoreInput) (*fraud.ContractScoreResult, error) {
	if m.fail {
		return nil, errors.New("ml service unavailable")
	}
	return &fraud.ContractScoreResult{Score: 0.2, Flags: []string{"No prior payroll history"}}, nil
}
func (m *mockScorer) ScoreEmployer(_ context.Context, _ string) (*fraud.EmployerScoreResult, error) {
	return &fraud.EmployerScoreResult{CredibilityScore: 0.75}, nil
}

type memContractRepo struct {
	items map[string]*models.LabourContract
}

func (r *memContractRepo) Save(_ context.Context, c *models.LabourContract) error {
	r.items[c.ContractID] = c
	return nil
}
func (r *memContractRepo) FindByID(_ context.Context, id string) (*models.LabourContract, error) {
	c, ok := r.items[id]
	if !ok {
		return nil, errors.New("not found")
	}
	return c, nil
}
func (r *memContractRepo) FindByEmployer(_ context.Context, emp string) ([]*models.LabourContract, error) {
	var out []*models.LabourContract
	for _, c := range r.items {
		if c.EmployerAddress == emp {
			out = append(out, c)
		}
	}
	return out, nil
}
func (r *memContractRepo) FindByWorkerIDHash(_ context.Context, _ string) ([]*models.LabourContract, error) {
	return nil, nil
}
func (r *memContractRepo) UpdateStatus(_ context.Context, id, status string) error {
	if c, ok := r.items[id]; ok {
		c.Status = models.ContractStatus(status)
	}
	return nil
}
func (r *memContractRepo) UpdateFraudScore(_ context.Context, _ string, _ float64, _ []string) error {
	return nil
}

type memDisputeRepo struct {
	items map[string]*models.Dispute
}

func (r *memDisputeRepo) Save(_ context.Context, d *models.Dispute) error {
	r.items[d.DisputeID] = d
	return nil
}
func (r *memDisputeRepo) FindByID(_ context.Context, id string) (*models.Dispute, error) {
	d, ok := r.items[id]
	if !ok {
		return nil, errors.New("not found")
	}
	return d, nil
}
func (r *memDisputeRepo) FindByContract(_ context.Context, cid string) ([]*models.Dispute, error) {
	var out []*models.Dispute
	for _, d := range r.items {
		if d.ContractID == cid {
			out = append(out, d)
		}
	}
	return out, nil
}
func (r *memDisputeRepo) FindByEmployer(_ context.Context, _ string) ([]*models.Dispute, error) {
	return nil, nil
}
func (r *memDisputeRepo) UpdateStatus(_ context.Context, id, status string) error {
	if d, ok := r.items[id]; ok {
		d.Status = models.DisputeStatus(status)
	}
	return nil
}

type memDeviceRepo struct {
	keys map[string]string
}

func (r *memDeviceRepo) Register(_ context.Context, workerIDHash, pubKey string) error {
	r.keys[workerIDHash] = pubKey
	return nil
}
func (r *memDeviceRepo) FindPublicKey(_ context.Context, workerIDHash string) (string, error) {
	k, ok := r.keys[workerIDHash]
	if !ok {
		return "", errors.New("not found")
	}
	return k, nil
}
func (r *memDeviceRepo) TouchLastSeen(_ context.Context, _ string) error { return nil }

type memPayrollRepo struct {
	records []db.PaymentRecord
}

func (r *memPayrollRepo) SavePayment(_ context.Context, _ string, _ int, _ int64, _ string) error {
	return nil
}
func (r *memPayrollRepo) SaveMissedPayment(_ context.Context, _ string, _ int, _ int64) error {
	return nil
}
func (r *memPayrollRepo) GetPaymentHistory(_ context.Context, contractID string) ([]db.PaymentRecord, error) {
	var out []db.PaymentRecord
	for _, rec := range r.records {
		if rec.ContractID == contractID {
			out = append(out, rec)
		}
	}
	return out, nil
}

// ── Tests ─────────────────────────────────────────────────────────────────────

var validHex64 = strings.Repeat("a", 64)

func TestContractHandler_CreateAndVerify(t *testing.T) {
	repo := &memContractRepo{items: map[string]*models.LabourContract{}}
	h := NewContractHandler(zap.NewNop(), &mockStellar{}, &mockIPFS{intact: true}, &mockScorer{}, repo)

	// Invalid request -> 400
	badReq := httptest.NewRequest(http.MethodPost, "/api/v1/contracts", bytes.NewBufferString(`{"employerAddress":""}`))
	badRec := httptest.NewRecorder()
	h.Create(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid contract, got %d", badRec.Code)
	}

	// Valid request -> 201
	body, _ := json.Marshal(models.CreateContractRequest{
		EmployerAddress:    "GEMP123",
		WorkerIDHash:       validHex64,
		TermsCID:           "bafyterms",
		TermsHash:          validHex64,
		JobCategory:        models.JobConstruction,
		DestinationCountry: "AE",
		MonthlySalaryUSDC:  550,
		DurationMonths:     12,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/contracts", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	h.Create(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	// Verify via chi URL param -> 200 and isIntact=true
	r := chi.NewRouter()
	r.Get("/api/v1/contracts/{contractId}/verify", h.Verify)
	vReq := httptest.NewRequest(http.MethodGet, "/api/v1/contracts/contract_1/verify", nil)
	vRec := httptest.NewRecorder()
	r.ServeHTTP(vRec, vReq)
	if vRec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", vRec.Code)
	}
	var vResp models.ContractVerifyResponse
	if err := json.NewDecoder(vRec.Body).Decode(&vResp); err != nil {
		t.Fatalf("decode verify response: %v", err)
	}
	if !vResp.IsIntact || vResp.MonthlySalaryUSDC != 550 {
		t.Fatalf("unexpected verify response: %+v", vResp)
	}
}

func TestAuthAndDisputeFlow(t *testing.T) {
	devices := &memDeviceRepo{keys: map[string]string{}}
	authH := NewAuthHandler(zap.NewNop(), devices, "secret-key")

	seed := sha256.Sum256([]byte(validHex64 + ":123456"))
	priv := ed25519.NewKeyFromSeed(seed[:])
	pubB64 := base64.StdEncoding.EncodeToString(priv.Public().(ed25519.PublicKey))

	// 1. Register worker device
	regBody, _ := json.Marshal(map[string]string{
		"workerIdHash":    validHex64,
		"publicKeyBase64": pubB64,
	})
	regReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/worker/register", bytes.NewReader(regBody))
	regRec := httptest.NewRecorder()
	authH.RegisterWorker(regRec, regReq)
	if regRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on register, got %d: %s", regRec.Code, regRec.Body.String())
	}

	// 2. Issue worker JWT
	ts := time.Now().UTC().Unix()
	authPayload := fmt.Sprintf("auth:%s:%d", validHex64, ts)
	authSig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(authPayload)))
	tokBody, _ := json.Marshal(map[string]any{
		"workerIdHash": validHex64,
		"timestamp":    ts,
		"signature":    authSig,
	})
	tokReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/worker/token", bytes.NewReader(tokBody))
	tokRec := httptest.NewRecorder()
	authH.IssueWorkerToken(tokRec, tokReq)
	if tokRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on token, got %d: %s", tokRec.Code, tokRec.Body.String())
	}

	// 3. Raise dispute with invalid signature -> 401
	disputeRepo := &memDisputeRepo{items: map[string]*models.Dispute{}}
	dispH := NewDisputeHandler(zap.NewNop(), &mockStellar{}, disputeRepo, devices)

	badDispBody, _ := json.Marshal(models.RaiseDisputeRequest{
		ContractID:         "contract_1",
		WorkerIDHash:       validHex64,
		ClaimType:          models.ClaimWageTheft,
		AmountClaimedUSDC:  500,
		EvidenceCID:        "bafyevidence",
		EvidenceHash:       validHex64,
		WorkerPINSignature: base64.StdEncoding.EncodeToString(make([]byte, ed25519.SignatureSize)),
	})
	badDispReq := httptest.NewRequest(http.MethodPost, "/api/v1/disputes", bytes.NewReader(badDispBody))
	badDispRec := httptest.NewRecorder()
	dispH.Raise(badDispRec, badDispReq)
	if badDispRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for bad signature, got %d", badDispRec.Code)
	}

	// 4. Raise dispute with valid signature -> 201
	dispPayload := fmt.Sprintf("%s:%s:%s", "contract_1", validHex64, validHex64)
	dispSig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(dispPayload)))
	goodDispBody, _ := json.Marshal(models.RaiseDisputeRequest{
		ContractID:         "contract_1",
		WorkerIDHash:       validHex64,
		ClaimType:          models.ClaimWageTheft,
		AmountClaimedUSDC:  500,
		EvidenceCID:        "bafyevidence",
		EvidenceHash:       validHex64,
		WorkerPINSignature: dispSig,
	})
	goodDispReq := httptest.NewRequest(http.MethodPost, "/api/v1/disputes", bytes.NewReader(goodDispBody))
	goodDispRec := httptest.NewRecorder()
	dispH.Raise(goodDispRec, goodDispReq)
	if goodDispRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for valid dispute, got %d: %s", goodDispRec.Code, goodDispRec.Body.String())
	}
}

func TestPayrollHandler_GetHistory(t *testing.T) {
	repo := &memPayrollRepo{
		records: []db.PaymentRecord{
			{ContractID: "c1", Period: 202611, AmountPaidStroops: 5000000000, AmountContracted: 5000000000, StellarTxHash: "tx1"},
		},
	}
	h := NewPayrollHandler(zap.NewNop(), repo)

	r := chi.NewRouter()
	r.Get("/api/v1/contracts/{contractId}/payments", h.GetHistory)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/contracts/c1/payments", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var got []db.PaymentRecord
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("decode payments: %v", err)
	}
	if len(got) != 1 || got[0].Period != 202611 {
		t.Fatalf("unexpected payment records: %+v", got)
	}
}
