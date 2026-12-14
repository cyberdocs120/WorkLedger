package models

import "time"

// ClaimType mirrors the on-chain ClaimType enum.
type ClaimType string

const (
	ClaimWageTheft                  ClaimType = "WageTheft"
	ClaimContractSubstitution       ClaimType = "ContractSubstitution"
	ClaimEarlyTerminationWithoutPay ClaimType = "EarlyTerminationWithoutPay"
	ClaimHarassmentOrAbuse          ClaimType = "HarassmentOrAbuse"
	ClaimPassportConfiscation       ClaimType = "PassportConfiscation"
	ClaimIllegalDeductions          ClaimType = "IllegalDeductions"
	ClaimOther                      ClaimType = "Other"
)

// DisputeStatus mirrors the on-chain DisputeStatus enum.
type DisputeStatus string

const (
	DisputeOpen                   DisputeStatus = "Open"
	DisputeUnderReview            DisputeStatus = "UnderReview"
	DisputeResolvedWorkerFavour   DisputeStatus = "ResolvedWorkerFavour"
	DisputeResolvedEmployerFavour DisputeStatus = "ResolvedEmployerFavour"
	DisputeResolvedSettled        DisputeStatus = "ResolvedSettled"
	DisputeEscalatedToRegulator   DisputeStatus = "EscalatedToRegulator"
	DisputeWithdrawn              DisputeStatus = "Withdrawn"
)

// Dispute is the off-chain mirror of the on-chain Dispute record.
type Dispute struct {
	DisputeID            string        `db:"dispute_id"              json:"disputeId"`
	ContractID           string        `db:"contract_id"             json:"contractId"`
	EmployerAddress      string        `db:"employer_address"        json:"employerAddress"`
	WorkerIDHash         string        `db:"worker_id_hash"          json:"workerIdHash"`
	ClaimType            ClaimType     `db:"claim_type"              json:"claimType"`
	AmountClaimedStroops int64         `db:"amount_claimed_stroops"  json:"amountClaimedStroops"`
	EvidenceCID          string        `db:"evidence_cid"            json:"evidenceCid"`
	EvidenceHash         string        `db:"evidence_hash"           json:"evidenceHash"`
	RaisedAt             time.Time     `db:"raised_at"               json:"raisedAt"`
	ResolvedAt           *time.Time    `db:"resolved_at"             json:"resolvedAt,omitempty"`
	Status               DisputeStatus `db:"status"                  json:"status"`
	ResolutionCID        *string       `db:"resolution_cid"          json:"resolutionCid,omitempty"`
	StellarTxHash        string        `db:"stellar_tx_hash"         json:"stellarTxHash"`
}

// RaiseDisputeRequest is the payload sent by the worker app.
type RaiseDisputeRequest struct {
	ContractID           string    `json:"contractId"           validate:"required"`
	WorkerIDHash         string    `json:"workerIdHash"         validate:"required,len=64,hexadecimal"`
	ClaimType            ClaimType `json:"claimType"            validate:"required"`
	// Amount in USDC — 0 for non-financial claims.
	AmountClaimedUSDC    float64   `json:"amountClaimedUsdc"    validate:"min=0"`
	// EvidenceCID: IPFS CID of the evidence package, already uploaded by the app.
	EvidenceCID          string    `json:"evidenceCid"          validate:"required"`
	EvidenceHash         string    `json:"evidenceHash"         validate:"required,len=64,hexadecimal"`
	// WorkerPINSignature: PIN-derived Ed25519 signature over the dispute payload.
	// Proves the worker authorised this submission without a Stellar wallet.
	WorkerPINSignature   string    `json:"workerPinSignature"   validate:"required"`
}
