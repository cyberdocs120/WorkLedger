package stellar

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"time"

	"github.com/stellar/go/xdr"
	"go.uber.org/zap"
)

// LedgerEvent represents a relevant event emitted by one of the
// WorkLedger Soroban contracts, extracted from a Stellar ledger.
type LedgerEvent struct {
	ContractAddress string
	EventType       string // "COMMIT", "ACKED", "STATUS", "PAID", "MISSED", "RAISED", "ESC_DEP", "ESC_REL"
	ContractID      string
	Ledger          uint32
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
// advancing lastLedgerSeq as ledgers close.
type LedgerStreamer struct {
	log           *zap.Logger
	rpc           *SorobanRPCClient
	contractAddrs []string
	handlers      map[string][]EventHandler
	lastLedgerSeq uint32
	cursor        string
	pollInterval  time.Duration
}

func NewLedgerStreamer(
	log *zap.Logger,
	rpcURL string,
	contractAddrs []string,
	lastLedgerSeq uint32,
) *LedgerStreamer {
	return &LedgerStreamer{
		log:           log,
		rpc:           NewSorobanRPCClient(rpcURL),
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
	if len(s.contractAddrs) == 0 {
		return nil
	}

	res, err := s.rpc.GetEvents(ctx, s.lastLedgerSeq, s.contractAddrs, s.cursor, 100)
	if err != nil {
		return err
	}

	for _, ev := range res.Events {
		if !ev.InSuccessfulContractCall {
			continue
		}
		parsed := decodeRPCEvent(ev)
		for _, h := range s.handlers[parsed.EventType] {
			if err := h(ctx, parsed); err != nil {
				s.log.Error("event handler failed",
					zap.String("eventType", parsed.EventType),
					zap.String("contractId", parsed.ContractID),
					zap.Error(err),
				)
			}
		}
		if ev.PagingToken != "" {
			s.cursor = ev.PagingToken
		}
	}

	if res.Cursor != "" {
		s.cursor = res.Cursor
	}
	if res.LatestLedger > s.lastLedgerSeq {
		s.lastLedgerSeq = res.LatestLedger
	}
	return nil
}

func decodeRPCEvent(ev RPCEvent) LedgerEvent {
	parsed := LedgerEvent{
		ContractAddress: ev.ContractID,
		Ledger:          ev.Ledger,
		RawTopics:       ev.Topic,
		RawData:         ev.Value,
	}
	if t, err := time.Parse(time.RFC3339, ev.LedgerClosedAt); err == nil {
		parsed.Timestamp = t
	}

	if len(ev.Topic) > 0 {
		if val, err := decodeScValBase64(ev.Topic[0]); err == nil && val.Sym != nil {
			parsed.EventType = string(*val.Sym)
		}
	}
	if len(ev.Topic) > 1 {
		if val, err := decodeScValBase64(ev.Topic[1]); err == nil && val.Bytes != nil {
			parsed.ContractID = hex.EncodeToString(*val.Bytes)
		}
	}
	return parsed
}

func decodeScValBase64(b64 string) (xdr.ScVal, error) {
	var val xdr.ScVal
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return val, err
	}
	if err := val.UnmarshalBinary(raw); err != nil {
		return val, err
	}
	return val, nil
}

// ── Payroll monitor ───────────────────────────────────────────────────────────

// DueContract represents an active contract whose payroll is due for a period.
type DueContract struct {
	ContractID        string
	AmountDueStroops  int64
}

// DueContractRepository queries contracts that have missed a payroll period.
type DueContractRepository interface {
	GetDueContracts(ctx context.Context, period int) ([]DueContract, error)
}

// PayrollMonitor runs alongside the LedgerStreamer and writes missed-payment
// records to Soroban when a payroll date passes without a confirmed payment.
type PayrollMonitor struct {
	log     *zap.Logger
	stellar Client
	repo    DueContractRepository
}

func NewPayrollMonitor(log *zap.Logger, stellar Client, repo ...DueContractRepository) *PayrollMonitor {
	var r DueContractRepository
	if len(repo) > 0 {
		r = repo[0]
	}
	return &PayrollMonitor{log: log, stellar: stellar, repo: r}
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
	prev := now.AddDate(0, -1, 0)
	period := prev.Year()*100 + int(prev.Month())

	m.log.Info("checking missed payments", zap.Int("period", period))
	if m.repo == nil || m.stellar == nil {
		return
	}

	due, err := m.repo.GetDueContracts(ctx, period)
	if err != nil {
		m.log.Error("failed to query due contracts", zap.Int("period", period), zap.Error(err))
		return
	}

	for _, c := range due {
		txHash, err := m.stellar.RecordMissedPayment(ctx, MissedPaymentParams{
			ContractID: c.ContractID,
			Period:     period,
			AmountDue:  c.AmountDueStroops,
		})
		if err != nil {
			m.log.Error("failed to record missed payment on-chain",
				zap.String("contractId", c.ContractID),
				zap.Int("period", period),
				zap.Error(err),
			)
			continue
		}
		m.log.Info("recorded missed payment on-chain",
			zap.String("contractId", c.ContractID),
			zap.Int("period", period),
			zap.String("txHash", txHash),
		)
	}
}
