package models

import (
	"time"
)

// ContractStatus mirrors the on-chain ContractStatus enum.
type ContractStatus string

const (
	StatusPendingWorkerAck ContractStatus = "PendingWorkerAck"
	StatusActive           ContractStatus = "Active"
	StatusCompleted        ContractStatus = "Completed"
	StatusTerminated       ContractStatus = "Terminated"
	StatusDisputed         ContractStatus = "Disputed"
	StatusCancelled        ContractStatus = "Cancelled"
)

// JobCategory mirrors the on-chain JobCategory enum.
type JobCategory string

const (
	JobDomesticWork  JobCategory = "DomesticWork"
	JobConstruction  JobCategory = "Construction"
	JobAgriculture   JobCategory = "Agriculture"
	JobHealthcare    JobCategory = "Healthcare"
	JobManufacturing JobCategory = "Manufacturing"
	JobHospitality   JobCategory = "Hospitality"
	JobTransport     JobCategory = "Transport"
	JobOther         JobCategory = "Other"
)

// LabourContract is the off-chain mirror of the on-chain LabourContract.
// PII fields (WorkerName, PassportNumber, etc.) are stored encrypted in
// the encrypted_metadata JSONB column and never exposed in API responses.
type LabourContract struct {
	ContractID             string         `db:"contract_id"              json:"contractId"`
	EmployerAddress        string         `db:"employer_address"         json:"employerAddress"`
	WorkerIDHash           string         `db:"worker_id_hash"           json:"workerIdHash"`
	TermsCID               string         `db:"terms_cid"                json:"termsCid"`
	TermsHash              string         `db:"terms_hash"               json:"termsHash"`
	JobCategory            JobCategory    `db:"job_category"             json:"jobCategory"`
	DestinationCountry     string         `db:"destination_country"      json:"destinationCountry"`
	Currency               string         `db:"currency"                 json:"currency,omitempty"`
	MonthlySalaryStroops   int64          `db:"monthly_salary_stroops"   json:"monthlySalaryStroops"`
	DurationMonths         int            `db:"duration_months"          json:"durationMonths"`
	CommittedAt            time.Time      `db:"committed_at"             json:"committedAt"`
	AcknowledgedAt         *time.Time     `db:"acknowledged_at"          json:"acknowledgedAt,omitempty"`
	Status                 ContractStatus `db:"status"                   json:"status"`
	StellarTxHash          string         `db:"stellar_tx_hash"          json:"stellarTxHash"`
	// FraudScore is populated by the ML service after contract creation.
	FraudScore             *float64       `db:"fraud_score"              json:"fraudScore,omitempty"`
	FraudFlags             []string       `db:"fraud_flags"              json:"fraudFlags,omitempty"`
	CreatedAt              time.Time      `db:"created_at"               json:"createdAt"`
	UpdatedAt              time.Time      `db:"updated_at"               json:"updatedAt"`
}

// CreateContractRequest is the payload sent by the employer dashboard.
type CreateContractRequest struct {
	// Employer's Stellar address — must match the authenticated JWT subject.
	EmployerAddress      string      `json:"employerAddress"      validate:"required,stellar_address"`
	// SHA-256 of the worker's national ID. Never the ID itself.
	WorkerIDHash         string      `json:"workerIdHash"         validate:"required,len=64,hexadecimal"`
	// IPFS CID (v1) of the signed contract PDF, already uploaded by the caller.
	TermsCID             string      `json:"termsCid"             validate:"required"`
	// SHA-256 hex of the contract PDF.
	TermsHash            string      `json:"termsHash"            validate:"required,len=64,hexadecimal"`
	JobCategory          JobCategory `json:"jobCategory"          validate:"required"`
	DestinationCountry   string      `json:"destinationCountry"   validate:"required,len=2"`
	// Settlement stablecoin: USDC (default), EURC, PYUSD, or USDT0.
	Currency             string      `json:"currency,omitempty"`
	// Monthly salary in stablecoin units (not stroops — API accepts human-readable amount).
	MonthlySalaryUSDC    float64     `json:"monthlySalaryUsdc"    validate:"required,gt=0"`
	DurationMonths       int         `json:"durationMonths"       validate:"required,min=1,max=60"`
}

// ContractVerifyResponse is returned when a worker scans a QR code.
type ContractVerifyResponse struct {
	ContractID           string         `json:"contractId"`
	Status               ContractStatus `json:"status"`
	// IsIntact is true if the on-chain terms_hash matches the IPFS document.
	IsIntact             bool           `json:"isIntact"`
	JobCategory          JobCategory    `json:"jobCategory"`
	DestinationCountry   string         `json:"destinationCountry"`
	// MonthlySalaryUSDC is returned in human-readable form for the worker app.
	MonthlySalaryUSDC    float64        `json:"monthlySalaryUsdc"`
	DurationMonths       int            `json:"durationMonths"`
	CommittedAt          time.Time      `json:"committedAt"`
	AcknowledgedAt       *time.Time     `json:"acknowledgedAt,omitempty"`
	// TermsURL is the IPFS gateway URL for the worker to read the full PDF.
	TermsURL             string         `json:"termsUrl"`
}
