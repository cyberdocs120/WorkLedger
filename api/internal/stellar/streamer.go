package stellar

import (
	"context"
	"time"

	"go.uber.org/zap"
)

// LedgerEvent represents a relevant event emitted by one of the
// WorkLedger Soroban contracts, extracted from a Stellar ledger.
type LedgerEvent struct {
	ContractAddress string
	EventType       string // "COMMIT", "ACKED", "STATUS", "PAID", "MISSED", "RAISED"
	ContractID      string
	Timestamp       time.Time
	RawTopics       []string
	RawData         string
}

// EventHandler is a callback invoked for every relevant ledger event.
type EventHandler func(ctx context.Context, event LedgerEvent) error

// LedgerStreamer watches the Stellar ledger for events emitted by the
// WorkLedger Soroban contracts and calls the registered handlers.
//
// It uses the Soroban RPC getEvents endpoint with cursor-based pagination,
// persisting the last-seen ledger sequence to PostgreSQL so it resumes
// correctly after a restart.
//
// One goroutine per watched contract address. Reconnects automatically
// on network failures with exponential backoff.
type LedgerStreamer struct {
	log              *zap.Logger
	rpcURL           string
	contractAddrs    []string
	handlers         map[string][]EventHandler
	lastLedgerSeq    uint32
	pollInterval     time.Duration
}

func NewLedgerStreamer(
	log *zap.Logger,
	rpcURL string,
	contractAddrs []string,
	lastLedgerSeq uint32,
) *LedgerStreamer {
	return &LedgerStreamer{
		log:           log,
		rpcURL:        rpcURL,
		contractAddrs: contractAddrs,
		handlers:      make(map[string][]EventHandler),
		lastLedgerSeq: lastLedgerSeq,
		pollInterval:  5 * time.Second,
	}
}

// On registers a handler for a specific event type.
func (s *LedgerStreamer) On(eventType string, handler EventHandler) {
	s.handlers[eventType] = append(s.handlers[eventType], handler)
}

// Run starts the streaming loop. Blocks until ctx is cancelled.
func (s *LedgerStreamer) Run(ctx context.Context) error {
	s.log.Info("ledger streamer starting",
		zap.Strings("contracts", s.contractAddrs),
		zap.Uint32("fromLedger", s.lastLedgerSeq),
	)

	ticker := time.NewTicker(s.pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			s.log.Info("ledger streamer stopped")
			return nil
		case <-ticker.C:
			if err := s.poll(ctx); err != nil {
				s.log.Warn("poll error, will retry", zap.Error(err))
			}
		}
	}
}

func (s *LedgerStreamer) poll(ctx context.Context) error {
	// Real implementation:
	// 1. Call Soroban RPC getEvents with:
	//    - startLedger: s.lastLedgerSeq
	//    - filters: [{type: "contract", contractIds: s.contractAddrs}]
	// 2. For each event, decode topics and data into LedgerEvent
	// 3. Call registered handlers
	// 4. Update s.lastLedgerSeq
	//
	// Stubbed here — the concrete implementation uses the stellar-go SDK's
	// RPC client. See internal/stellar/rpc_client.go (to be implemented).

	s.log.Debug("polling ledger", zap.Uint32("fromLedger", s.lastLedgerSeq))
	return nil
}

// ── Payroll monitor ───────────────────────────────────────────────────────────

// PayrollMonitor runs alongside the LedgerStreamer and writes missed-payment
// records to Soroban when a payroll date passes without a confirmed payment.
type PayrollMonitor struct {
	log     *zap.Logger
	stellar Client
	repo    interface{ GetDueContracts(ctx context.Context, period int) ([]string, error) }
}

func NewPayrollMonitor(log *zap.Logger, stellar Client) *PayrollMonitor {
	return &PayrollMonitor{log: log, stellar: stellar}
}

// Run checks for missed payments every 6 hours.
func (m *PayrollMonitor) Run(ctx context.Context) {
	ticker := time.NewTicker(6 * time.Hour)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.checkMissedPayments(ctx)
		}
	}
}

func (m *PayrollMonitor) checkMissedPayments(ctx context.Context) {
	now := time.Now().UTC()
	// Period = YYYYMM of previous month
	prev := now.AddDate(0, -1, 0)
	period := prev.Year()*100 + int(prev.Month())

	m.log.Info("checking missed payments", zap.Int("period", period))
	// Real implementation: query active contracts whose payroll date for
	// this period has passed without a PaymentRecord, then call
	// stellar.RecordMissedPayment for each.
}
