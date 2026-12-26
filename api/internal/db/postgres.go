package db

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/cyberdocs120/workledger/api/internal/models"
)

// PostgresContractRepo is the production ContractRepository backed by PostgreSQL.
type PostgresContractRepo struct {
	pool *pgxpool.Pool
}

func NewPostgresContractRepo(pool *pgxpool.Pool) *PostgresContractRepo {
	return &PostgresContractRepo{pool: pool}
}

func (r *PostgresContractRepo) Save(ctx context.Context, c *models.LabourContract) error {
	flags, _ := json.Marshal(c.FraudFlags)
	_, err := r.pool.Exec(ctx, `
		INSERT INTO labour_contracts (
			contract_id, employer_address, worker_id_hash, terms_cid, terms_hash,
			job_category, destination_country, monthly_salary_stroops, duration_months,
			committed_at, acknowledged_at, status, stellar_tx_hash, fraud_score, fraud_flags,
			created_at, updated_at
		) VALUES (
			$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,NOW(),NOW()
		)`,
		c.ContractID, c.EmployerAddress, c.WorkerIDHash, c.TermsCID, c.TermsHash,
		c.JobCategory, c.DestinationCountry, c.MonthlySalaryStroops, c.DurationMonths,
		c.CommittedAt, c.AcknowledgedAt, c.Status, c.StellarTxHash,
		c.FraudScore, flags,
	)
	return err
}

func (r *PostgresContractRepo) FindByID(ctx context.Context, contractID string) (*models.LabourContract, error) {
	row := r.pool.QueryRow(ctx, `
		SELECT contract_id, employer_address, worker_id_hash, terms_cid, terms_hash,
		       job_category, destination_country, monthly_salary_stroops, duration_months,
		       committed_at, acknowledged_at, status, stellar_tx_hash, fraud_score, fraud_flags,
		       created_at, updated_at
		FROM labour_contracts WHERE contract_id = $1
	`, contractID)

	var c models.LabourContract
	var flagsJSON []byte
	err := row.Scan(
		&c.ContractID, &c.EmployerAddress, &c.WorkerIDHash, &c.TermsCID, &c.TermsHash,
		&c.JobCategory, &c.DestinationCountry, &c.MonthlySalaryStroops, &c.DurationMonths,
		&c.CommittedAt, &c.AcknowledgedAt, &c.Status, &c.StellarTxHash,
		&c.FraudScore, &flagsJSON,
		&c.CreatedAt, &c.UpdatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("contract not found: %w", err)
	}
	_ = json.Unmarshal(flagsJSON, &c.FraudFlags)
	return &c, nil
}

func (r *PostgresContractRepo) FindByEmployer(ctx context.Context, employer string) ([]*models.LabourContract, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT contract_id, employer_address, worker_id_hash, terms_cid, terms_hash,
		       job_category, destination_country, monthly_salary_stroops, duration_months,
		       committed_at, acknowledged_at, status, stellar_tx_hash, fraud_score, fraud_flags,
		       created_at, updated_at
		FROM labour_contracts WHERE employer_address = $1 ORDER BY committed_at DESC
	`, employer)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []*models.LabourContract
	for rows.Next() {
		var c models.LabourContract
		var flagsJSON []byte
		if err := rows.Scan(
			&c.ContractID, &c.EmployerAddress, &c.WorkerIDHash, &c.TermsCID, &c.TermsHash,
			&c.JobCategory, &c.DestinationCountry, &c.MonthlySalaryStroops, &c.DurationMonths,
			&c.CommittedAt, &c.AcknowledgedAt, &c.Status, &c.StellarTxHash,
			&c.FraudScore, &flagsJSON,
			&c.CreatedAt, &c.UpdatedAt,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(flagsJSON, &c.FraudFlags)
		results = append(results, &c)
	}
	return results, rows.Err()
}

func (r *PostgresContractRepo) FindByWorkerIDHash(ctx context.Context, workerIDHash string) ([]*models.LabourContract, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT contract_id, employer_address, worker_id_hash, terms_cid, terms_hash,
		       job_category, destination_country, monthly_salary_stroops, duration_months,
		       committed_at, acknowledged_at, status, stellar_tx_hash, fraud_score, fraud_flags,
		       created_at, updated_at
		FROM labour_contracts WHERE worker_id_hash = $1 ORDER BY committed_at DESC
	`, workerIDHash)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []*models.LabourContract
	for rows.Next() {
		var c models.LabourContract
		var flagsJSON []byte
		if err := rows.Scan(
			&c.ContractID, &c.EmployerAddress, &c.WorkerIDHash, &c.TermsCID, &c.TermsHash,
			&c.JobCategory, &c.DestinationCountry, &c.MonthlySalaryStroops, &c.DurationMonths,
			&c.CommittedAt, &c.AcknowledgedAt, &c.Status, &c.StellarTxHash,
			&c.FraudScore, &flagsJSON,
			&c.CreatedAt, &c.UpdatedAt,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(flagsJSON, &c.FraudFlags)
		results = append(results, &c)
	}
	return results, rows.Err()
}

func (r *PostgresContractRepo) UpdateStatus(ctx context.Context, contractID, status string) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE labour_contracts SET status = $1, updated_at = NOW() WHERE contract_id = $2`,
		status, contractID,
	)
	return err
}

func (r *PostgresContractRepo) UpdateFraudScore(ctx context.Context, contractID string, score float64, flags []string) error {
	flagsJSON, _ := json.Marshal(flags)
	_, err := r.pool.Exec(ctx,
		`UPDATE labour_contracts SET fraud_score = $1, fraud_flags = $2, updated_at = NOW() WHERE contract_id = $3`,
		score, flagsJSON, contractID,
	)
	return err
}

// ── DisputeRepository ─────────────────────────────────────────────────────────

type PostgresDisputeRepo struct {
	pool *pgxpool.Pool
}

func NewPostgresDisputeRepo(pool *pgxpool.Pool) *PostgresDisputeRepo {
	return &PostgresDisputeRepo{pool: pool}
}

func (r *PostgresDisputeRepo) Save(ctx context.Context, d *models.Dispute) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO disputes (
			dispute_id, contract_id, employer_address, worker_id_hash,
			claim_type, amount_claimed_stroops, evidence_cid, evidence_hash,
			raised_at, status, stellar_tx_hash
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		d.DisputeID, d.ContractID, d.EmployerAddress, d.WorkerIDHash,
		d.ClaimType, d.AmountClaimedStroops, d.EvidenceCID, d.EvidenceHash,
		d.RaisedAt, d.Status, d.StellarTxHash,
	)
	return err
}

func (r *PostgresDisputeRepo) FindByID(ctx context.Context, disputeID string) (*models.Dispute, error) {
	row := r.pool.QueryRow(ctx, `
		SELECT dispute_id, contract_id, employer_address, worker_id_hash,
		       claim_type, amount_claimed_stroops, evidence_cid, evidence_hash,
		       raised_at, resolved_at, status, resolution_cid, stellar_tx_hash
		FROM disputes WHERE dispute_id = $1
	`, disputeID)

	var d models.Dispute
	err := row.Scan(
		&d.DisputeID, &d.ContractID, &d.EmployerAddress, &d.WorkerIDHash,
		&d.ClaimType, &d.AmountClaimedStroops, &d.EvidenceCID, &d.EvidenceHash,
		&d.RaisedAt, &d.ResolvedAt, &d.Status, &d.ResolutionCID, &d.StellarTxHash,
	)
	if err != nil {
		return nil, fmt.Errorf("dispute not found: %w", err)
	}
	return &d, nil
}

func (r *PostgresDisputeRepo) FindByContract(ctx context.Context, contractID string) ([]*models.Dispute, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT dispute_id, contract_id, employer_address, worker_id_hash,
		       claim_type, amount_claimed_stroops, evidence_cid, evidence_hash,
		       raised_at, resolved_at, status, resolution_cid, stellar_tx_hash
		FROM disputes WHERE contract_id = $1 ORDER BY raised_at DESC
	`, contractID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []*models.Dispute
	for rows.Next() {
		var d models.Dispute
		if err := rows.Scan(
			&d.DisputeID, &d.ContractID, &d.EmployerAddress, &d.WorkerIDHash,
			&d.ClaimType, &d.AmountClaimedStroops, &d.EvidenceCID, &d.EvidenceHash,
			&d.RaisedAt, &d.ResolvedAt, &d.Status, &d.ResolutionCID, &d.StellarTxHash,
		); err != nil {
			return nil, err
		}
		results = append(results, &d)
	}
	return results, rows.Err()
}

func (r *PostgresDisputeRepo) FindByEmployer(ctx context.Context, employer string) ([]*models.Dispute, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT dispute_id, contract_id, employer_address, worker_id_hash,
		       claim_type, amount_claimed_stroops, evidence_cid, evidence_hash,
		       raised_at, resolved_at, status, resolution_cid, stellar_tx_hash
		FROM disputes WHERE employer_address = $1 ORDER BY raised_at DESC
	`, employer)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []*models.Dispute
	for rows.Next() {
		var d models.Dispute
		if err := rows.Scan(
			&d.DisputeID, &d.ContractID, &d.EmployerAddress, &d.WorkerIDHash,
			&d.ClaimType, &d.AmountClaimedStroops, &d.EvidenceCID, &d.EvidenceHash,
			&d.RaisedAt, &d.ResolvedAt, &d.Status, &d.ResolutionCID, &d.StellarTxHash,
		); err != nil {
			return nil, err
		}
		results = append(results, &d)
	}
	return results, rows.Err()
}

func (r *PostgresDisputeRepo) UpdateStatus(ctx context.Context, disputeID, status string) error {
	now := time.Now().UTC()
	_, err := r.pool.Exec(ctx, `
		UPDATE disputes SET status = $1, resolved_at = CASE WHEN $1 LIKE 'Resolved%' THEN $2 ELSE resolved_at END
		WHERE dispute_id = $3
	`, status, now, disputeID)
	return err
}

// ── Worker Device Repo ────────────────────────────────────────────────────────

type PostgresWorkerDeviceRepo struct {
	pool *pgxpool.Pool
}

func NewPostgresWorkerDeviceRepo(pool *pgxpool.Pool) *PostgresWorkerDeviceRepo {
	return &PostgresWorkerDeviceRepo{pool: pool}
}

func (r *PostgresWorkerDeviceRepo) Register(ctx context.Context, workerIDHash, publicKeyBase64 string) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO worker_devices (worker_id_hash, public_key_base64, registered_at, last_seen_at)
		VALUES ($1, $2, NOW(), NOW())
		ON CONFLICT (worker_id_hash) DO UPDATE
		SET public_key_base64 = EXCLUDED.public_key_base64, last_seen_at = NOW()
	`, workerIDHash, publicKeyBase64)
	return err
}

func (r *PostgresWorkerDeviceRepo) FindPublicKey(ctx context.Context, workerIDHash string) (string, error) {
	var pubKey string
	err := r.pool.QueryRow(ctx, `
		SELECT public_key_base64 FROM worker_devices WHERE worker_id_hash = $1
	`, workerIDHash).Scan(&pubKey)
	if err != nil {
		return "", fmt.Errorf("worker device not found: %w", err)
	}
	return pubKey, nil
}

func (r *PostgresWorkerDeviceRepo) TouchLastSeen(ctx context.Context, workerIDHash string) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE worker_devices SET last_seen_at = NOW() WHERE worker_id_hash = $1
	`, workerIDHash)
	return err
}

// ── Payroll Repo ──────────────────────────────────────────────────────────────

type PostgresPayrollRepo struct {
	pool *pgxpool.Pool
}

func NewPostgresPayrollRepo(pool *pgxpool.Pool) *PostgresPayrollRepo {
	return &PostgresPayrollRepo{pool: pool}
}

func (r *PostgresPayrollRepo) SavePayment(ctx context.Context, contractID string, period int, amountStroops int64, txHash string) error {
	paymentID := fmt.Sprintf("%s:%d", contractID, period)
	_, err := r.pool.Exec(ctx, `
		INSERT INTO payment_records (
			payment_id, contract_id, period, amount_paid_stroops, amount_contracted_stroops,
			stellar_tx_hash, is_underpayment
		)
		SELECT $1, $2, $3, $4, c.monthly_salary_stroops, $5, ($4 < c.monthly_salary_stroops)
		FROM labour_contracts c WHERE c.contract_id = $2
		ON CONFLICT (payment_id) DO NOTHING
	`, paymentID, contractID, period, amountStroops, txHash)
	return err
}

func (r *PostgresPayrollRepo) SaveMissedPayment(ctx context.Context, contractID string, period int, amountDue int64) error {
	missedID := fmt.Sprintf("%s:missed:%d", contractID, period)
	_, err := r.pool.Exec(ctx, `
		INSERT INTO missed_payments (missed_id, contract_id, period, amount_due_stroops)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (contract_id, period) DO NOTHING
	`, missedID, contractID, period, amountDue)
	return err
}

func (r *PostgresPayrollRepo) GetPaymentHistory(ctx context.Context, contractID string) ([]PaymentRecord, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT contract_id, period, amount_paid_stroops, amount_contracted_stroops,
		       stellar_tx_hash, is_underpayment
		FROM payment_records
		WHERE contract_id = $1
		ORDER BY period DESC
	`, contractID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var records []PaymentRecord
	for rows.Next() {
		var rec PaymentRecord
		if err := rows.Scan(
			&rec.ContractID, &rec.Period, &rec.AmountPaidStroops,
			&rec.AmountContracted, &rec.StellarTxHash, &rec.IsUnderpayment,
		); err != nil {
			return nil, err
		}
		records = append(records, rec)
	}
	return records, rows.Err()
}

// DueContractInfo represents an active contract missing a payment record for a period.
type DueContractInfo struct {
	ContractID       string
	AmountDueStroops int64
}

// GetDueContracts returns active contracts that have no payment or missed-payment
// record for the given YYYYMM period.
func (r *PostgresPayrollRepo) GetDueContracts(ctx context.Context, period int) ([]DueContractInfo, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT c.contract_id, c.monthly_salary_stroops
		FROM labour_contracts c
		WHERE c.status = 'Active'
		  AND NOT EXISTS (
			SELECT 1 FROM payment_records p WHERE p.contract_id = c.contract_id AND p.period = $1
		  )
		  AND NOT EXISTS (
			SELECT 1 FROM missed_payments m WHERE m.contract_id = c.contract_id AND m.period = $1
		  )
	`, period)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var due []DueContractInfo
	for rows.Next() {
		var item DueContractInfo
		if err := rows.Scan(&item.ContractID, &item.AmountDueStroops); err != nil {
			return nil, err
		}
		due = append(due, item)
	}
	return due, rows.Err()
}
