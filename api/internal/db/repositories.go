package db

import (
	"context"

	"github.com/cyberdocs120/workledger/api/internal/models"
)

// ContractRepository persists and retrieves labour contracts from PostgreSQL.
type ContractRepository interface {
	Save(ctx context.Context, c *models.LabourContract) error
	FindByID(ctx context.Context, contractID string) (*models.LabourContract, error)
	FindByEmployer(ctx context.Context, employerAddress string) ([]*models.LabourContract, error)
	FindByWorkerIDHash(ctx context.Context, workerIDHash string) ([]*models.LabourContract, error)
	UpdateStatus(ctx context.Context, contractID, status string) error
	UpdateFraudScore(ctx context.Context, contractID string, score float64, flags []string) error
}

// DisputeRepository persists and retrieves disputes from PostgreSQL.
type DisputeRepository interface {
	Save(ctx context.Context, d *models.Dispute) error
	FindByID(ctx context.Context, disputeID string) (*models.Dispute, error)
	FindByContract(ctx context.Context, contractID string) ([]*models.Dispute, error)
	FindByEmployer(ctx context.Context, employerAddress string) ([]*models.Dispute, error)
	UpdateStatus(ctx context.Context, disputeID, status string) error
}

// PayrollRepository persists payroll records mirrored from the chain.
type PayrollRepository interface {
	SavePayment(ctx context.Context, contractID string, period int, amountStroops int64, txHash string) error
	SaveMissedPayment(ctx context.Context, contractID string, period int, amountDue int64) error
	GetPaymentHistory(ctx context.Context, contractID string) ([]PaymentRecord, error)
}

type PaymentRecord struct {
	ContractID           string
	Period               int
	AmountPaidStroops    int64
	AmountContracted     int64
	StellarTxHash        string
	IsUnderpayment       bool
}
