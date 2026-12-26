package stellar

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"
)

// Client is the abstraction over Stellar Horizon and Soroban RPC calls.
// The concrete implementation uses the stellar-go SDK.
// A mock is used in tests.
type Client interface {
	CommitContract(ctx context.Context, params CommitContractParams) (txHash, contractID string, err error)
	PrepareCommitContractTx(ctx context.Context, params CommitContractParams) (unsignedXDR, contractID string, err error)
	SubmitSignedTx(ctx context.Context, signedXDR string) (txHash string, err error)
	WorkerAcknowledge(ctx context.Context, contractID string) (txHash string, err error)
	WorkerAcknowledgeSigned(ctx context.Context, contractID string, workerPubKey, signature []byte) (txHash string, err error)
	RecordPayment(ctx context.Context, params RecordPaymentParams) (txHash string, err error)
	RecordMissedPayment(ctx context.Context, params MissedPaymentParams) (txHash string, err error)
	RaiseDispute(ctx context.Context, params RaiseDisputeParams) (txHash, disputeID string, err error)
	UpdateDisputeStatus(ctx context.Context, disputeID, status string, resolutionCID *string) (txHash string, err error)
	GetContractOnChain(ctx context.Context, contractID string) (*OnChainContract, error)
}

// ── Params ────────────────────────────────────────────────────────────────────

type CommitContractParams struct {
	EmployerAddress      string
	WorkerIDHash         string
	TermsCID             string
	TermsHash            string
	JobCategory          string
	DestinationCountry   string
	Currency             string
	MonthlySalaryStroops int64
	DurationMonths       int
}

type RecordPaymentParams struct {
	ContractID           string
	Period               int    // YYYYMM
	AmountPaidStroops    int64
	AmountContracted     int64
	StellarTxHash        string
}

type MissedPaymentParams struct {
	ContractID      string
	Period          int
	AmountDue       int64
}

type RaiseDisputeParams struct {
	ContractID           string
	EmployerAddress      string
	WorkerIDHash         string
	ClaimType            string
	AmountClaimedStroops int64
	EvidenceCID          string
	EvidenceHash         string
}

// OnChainContract mirrors the Soroban LabourContract struct for verification.
type OnChainContract struct {
	ContractID           string
	EmployerAddress      string
	WorkerIDHash         string
	TermsHash            string
	MonthlySalaryStroops int64
	DurationMonths       int
	Status               string
	CommittedAt          time.Time
}

// ── Contract ID derivation ────────────────────────────────────────────────────

// DeriveContractID produces the deterministic contract_id used both by the
// Go backend and the Soroban contract.
// contract_id = SHA-256(employer || worker_id_hash || timestamp_unix)
func DeriveContractID(employerAddress, workerIDHash string, committedAt time.Time) string {
	h := sha256.New()
	h.Write([]byte(employerAddress))
	h.Write([]byte(workerIDHash))
	h.Write([]byte(fmt.Sprintf("%d", committedAt.Unix())))
	return hex.EncodeToString(h.Sum(nil))
}

// DeriveDisputeID produces the deterministic dispute_id.
// dispute_id = SHA-256(contract_id || worker_id_hash || raised_at_unix)
func DeriveDisputeID(contractID, workerIDHash string, raisedAt time.Time) string {
	h := sha256.New()
	h.Write([]byte(contractID))
	h.Write([]byte(workerIDHash))
	h.Write([]byte(fmt.Sprintf("%d", raisedAt.Unix())))
	return hex.EncodeToString(h.Sum(nil))
}
