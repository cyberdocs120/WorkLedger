-- WorkLedger initial database schema
-- Run with: psql $DATABASE_URL -f migrations/001_initial.sql

CREATE EXTENSION IF NOT EXISTS "pgcrypto";

-- ── Labour contracts ──────────────────────────────────────────────────────────

CREATE TABLE labour_contracts (
    contract_id             TEXT        PRIMARY KEY,
    employer_address        TEXT        NOT NULL,
    worker_id_hash          TEXT        NOT NULL,
    terms_cid               TEXT        NOT NULL,
    terms_hash              TEXT        NOT NULL,
    job_category            TEXT        NOT NULL,
    destination_country     CHAR(2)     NOT NULL,
    monthly_salary_stroops  BIGINT      NOT NULL CHECK (monthly_salary_stroops > 0),
    duration_months         INTEGER     NOT NULL CHECK (duration_months BETWEEN 1 AND 60),
    committed_at            TIMESTAMPTZ NOT NULL,
    acknowledged_at         TIMESTAMPTZ,
    status                  TEXT        NOT NULL DEFAULT 'PendingWorkerAck',
    stellar_tx_hash         TEXT        NOT NULL,
    fraud_score             FLOAT,
    fraud_flags             JSONB       NOT NULL DEFAULT '[]',
    created_at              TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_contracts_employer    ON labour_contracts (employer_address);
CREATE INDEX idx_contracts_worker_hash ON labour_contracts (worker_id_hash);
CREATE INDEX idx_contracts_status      ON labour_contracts (status);
CREATE INDEX idx_contracts_country     ON labour_contracts (destination_country);

-- ── Payment records ───────────────────────────────────────────────────────────

CREATE TABLE payment_records (
    payment_id              TEXT        PRIMARY KEY,
    contract_id             TEXT        NOT NULL REFERENCES labour_contracts (contract_id),
    period                  INTEGER     NOT NULL, -- YYYYMM
    amount_paid_stroops     BIGINT      NOT NULL CHECK (amount_paid_stroops > 0),
    amount_contracted_stroops BIGINT    NOT NULL,
    stellar_tx_hash         TEXT        NOT NULL,
    is_underpayment         BOOLEAN     NOT NULL DEFAULT FALSE,
    recorded_at             TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_payments_contract ON payment_records (contract_id);
CREATE INDEX idx_payments_period   ON payment_records (period);

-- ── Missed payment records ────────────────────────────────────────────────────

CREATE TABLE missed_payments (
    missed_id               TEXT        PRIMARY KEY,
    contract_id             TEXT        NOT NULL REFERENCES labour_contracts (contract_id),
    period                  INTEGER     NOT NULL,
    amount_due_stroops      BIGINT      NOT NULL,
    subsequently_paid       BOOLEAN     NOT NULL DEFAULT FALSE,
    recorded_at             TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_missed_contract ON missed_payments (contract_id);
CREATE UNIQUE INDEX idx_missed_contract_period ON missed_payments (contract_id, period);

-- ── Disputes ──────────────────────────────────────────────────────────────────

CREATE TABLE disputes (
    dispute_id              TEXT        PRIMARY KEY,
    contract_id             TEXT        NOT NULL REFERENCES labour_contracts (contract_id),
    employer_address        TEXT        NOT NULL,
    worker_id_hash          TEXT        NOT NULL,
    claim_type              TEXT        NOT NULL,
    amount_claimed_stroops  BIGINT      NOT NULL DEFAULT 0,
    evidence_cid            TEXT        NOT NULL,
    evidence_hash           TEXT        NOT NULL,
    raised_at               TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    resolved_at             TIMESTAMPTZ,
    status                  TEXT        NOT NULL DEFAULT 'Open',
    resolution_cid          TEXT,
    stellar_tx_hash         TEXT        NOT NULL
);

CREATE INDEX idx_disputes_contract  ON disputes (contract_id);
CREATE INDEX idx_disputes_employer  ON disputes (employer_address);
CREATE INDEX idx_disputes_status    ON disputes (status);
CREATE INDEX idx_disputes_worker    ON disputes (worker_id_hash);

-- ── Worker device registry ────────────────────────────────────────────────────

CREATE TABLE worker_devices (
    worker_id_hash          TEXT        PRIMARY KEY,
    -- Ed25519 public key derived from SHA-256(worker_id_hash + pin)
    -- Registered during onboarding. Used to verify PIN signatures.
    public_key_base64       TEXT        NOT NULL,
    registered_at           TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_seen_at            TIMESTAMPTZ
);

-- ── Ledger cursor (for LedgerStreamer) ────────────────────────────────────────

CREATE TABLE ledger_cursor (
    id                      INTEGER     PRIMARY KEY DEFAULT 1,
    last_ledger_sequence    BIGINT      NOT NULL DEFAULT 0,
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT single_row   CHECK (id = 1)
);

INSERT INTO ledger_cursor (last_ledger_sequence) VALUES (0);
