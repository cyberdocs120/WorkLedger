package stellar

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"time"

	"github.com/stellar/go/clients/horizonclient"
	"github.com/stellar/go/keypair"
	"github.com/stellar/go/network"
	"github.com/stellar/go/protocols/horizon"
	"github.com/stellar/go/txnbuild"
	"github.com/stellar/go/xdr"
	"go.uber.org/zap"
)

// SorobanClient is the production implementation of Client.
// It calls the Soroban RPC endpoint to invoke WorkLedger smart contracts.
type SorobanClient struct {
	log            *zap.Logger
	horizon        *horizonclient.Client
	networkPass    string
	adminKeypair   *keypair.Full
	contractIDs    ContractIDs
}

// ContractIDs holds the deployed Soroban contract addresses.
type ContractIDs struct {
	ContractRegistry string
	PayrollLedger    string
	DisputeRegistry  string
}

func NewSorobanClient(log *zap.Logger) (*SorobanClient, error) {
	networkPass := os.Getenv("STELLAR_NETWORK_PASSPHRASE")
	if networkPass == "" {
		networkPass = network.TestNetworkPassphrase
	}

	adminSecret := os.Getenv("STELLAR_ADMIN_SECRET")
	if adminSecret == "" {
		return nil, fmt.Errorf("STELLAR_ADMIN_SECRET environment variable is required")
	}

	kp, err := keypair.ParseFull(adminSecret)
	if err != nil {
		return nil, fmt.Errorf("parsing admin keypair: %w", err)
	}

	horizonURL := os.Getenv("STELLAR_HORIZON_URL")
	if horizonURL == "" {
		horizonURL = "https://horizon-testnet.stellar.org"
	}

	hClient := horizonclient.DefaultTestNetClient
	if horizonURL != "https://horizon-testnet.stellar.org" {
		hClient = &horizonclient.Client{HorizonURL: horizonURL}
	}

	return &SorobanClient{
		log:         log,
		horizon:     hClient,
		networkPass: networkPass,
		adminKeypair: kp,
		contractIDs: ContractIDs{
			ContractRegistry: os.Getenv("CONTRACT_REGISTRY_ID"),
			PayrollLedger:    os.Getenv("PAYROLL_LEDGER_ID"),
			DisputeRegistry:  os.Getenv("DISPUTE_REGISTRY_ID"),
		},
	}, nil
}

// CommitContract invokes ContractRegistry.commit_contract on-chain.
func (c *SorobanClient) CommitContract(ctx context.Context, params CommitContractParams) (txHash, contractID string, err error) {
	now := time.Now().UTC()
	contractID = DeriveContractID(params.EmployerAddress, params.WorkerIDHash, now)

	c.log.Info("committing contract on-chain",
		zap.String("contractId", contractID),
		zap.String("employer", params.EmployerAddress),
	)

	// Convert contractID hex to [32]byte for Soroban BytesN<32>
	contractIDBytes, err := hex.DecodeString(contractID)
	if err != nil {
		return "", "", fmt.Errorf("invalid contract ID hex: %w", err)
	}

	termsHashBytes, err := hex.DecodeString(params.TermsHash)
	if err != nil {
		return "", "", fmt.Errorf("invalid terms hash hex: %w", err)
	}

	workerIDHashBytes, err := hex.DecodeString(params.WorkerIDHash)
	if err != nil {
		return "", "", fmt.Errorf("invalid worker ID hash hex: %w", err)
	}

	// Build Soroban invoke contract operation
	invokeOp := txnbuild.InvokeHostFunction{
		HostFunction: xdr.HostFunction{
			Type: xdr.HostFunctionTypeHostFunctionTypeInvokeContract,
			InvokeContract: &xdr.InvokeContractArgs{
				ContractAddress: contractAddressFromStr(c.contractIDs.ContractRegistry),
				FunctionName:    "commit_contract",
				Args: xdr.ScVec{
					scBytes(contractIDBytes),
					scAddress(params.EmployerAddress),
					scBytes(workerIDHashBytes),
					scString(params.TermsCID),
					scBytes(termsHashBytes),
					scSymbol(params.JobCategory),
					scString(params.DestinationCountry),
					scInt128(params.MonthlySalaryStroops),
					scUint32(uint32(params.DurationMonths)),
				},
			},
		},
	}

	txHash, err = c.submitTransaction(ctx, invokeOp)
	if err != nil {
		return "", "", fmt.Errorf("committing contract: %w", err)
	}

	return txHash, contractID, nil
}

// WorkerAcknowledge invokes ContractRegistry.worker_acknowledge on-chain.
func (c *SorobanClient) WorkerAcknowledge(ctx context.Context, contractID string) (string, error) {
	contractIDBytes, err := hex.DecodeString(contractID)
	if err != nil {
		return "", fmt.Errorf("invalid contract ID: %w", err)
	}

	invokeOp := txnbuild.InvokeHostFunction{
		HostFunction: xdr.HostFunction{
			Type: xdr.HostFunctionTypeHostFunctionTypeInvokeContract,
			InvokeContract: &xdr.InvokeContractArgs{
				ContractAddress: contractAddressFromStr(c.contractIDs.ContractRegistry),
				FunctionName:    "worker_acknowledge",
				Args:            xdr.ScVec{scBytes(contractIDBytes)},
			},
		},
	}

	return c.submitTransaction(ctx, invokeOp)
}

// RecordPayment invokes PayrollLedger.record_payment on-chain.
func (c *SorobanClient) RecordPayment(ctx context.Context, params RecordPaymentParams) (string, error) {
	paymentID := derivePaymentID(params.ContractID, params.Period)
	paymentIDBytes, _ := hex.DecodeString(paymentID)
	contractIDBytes, _ := hex.DecodeString(params.ContractID)
	txHashBytes := []byte(params.StellarTxHash)

	invokeOp := txnbuild.InvokeHostFunction{
		HostFunction: xdr.HostFunction{
			Type: xdr.HostFunctionTypeHostFunctionTypeInvokeContract,
			InvokeContract: &xdr.InvokeContractArgs{
				ContractAddress: contractAddressFromStr(c.contractIDs.PayrollLedger),
				FunctionName:    "record_payment",
				Args: xdr.ScVec{
					scBytes(paymentIDBytes),
					scBytes(contractIDBytes),
					scUint32(uint32(params.Period)),
					scInt128(params.AmountPaidStroops),
					scInt128(params.AmountContracted),
					scBytes(txHashBytes),
				},
			},
		},
	}

	return c.submitTransaction(ctx, invokeOp)
}

// RecordMissedPayment invokes PayrollLedger.record_missed_payment on-chain.
func (c *SorobanClient) RecordMissedPayment(ctx context.Context, params MissedPaymentParams) (string, error) {
	missedID := deriveMissedID(params.ContractID, params.Period)
	missedIDBytes, _ := hex.DecodeString(missedID)
	contractIDBytes, _ := hex.DecodeString(params.ContractID)

	invokeOp := txnbuild.InvokeHostFunction{
		HostFunction: xdr.HostFunction{
			Type: xdr.HostFunctionTypeHostFunctionTypeInvokeContract,
			InvokeContract: &xdr.InvokeContractArgs{
				ContractAddress: contractAddressFromStr(c.contractIDs.PayrollLedger),
				FunctionName:    "record_missed_payment",
				Args: xdr.ScVec{
					scBytes(missedIDBytes),
					scBytes(contractIDBytes),
					scUint32(uint32(params.Period)),
					scInt128(params.AmountDue),
				},
			},
		},
	}

	return c.submitTransaction(ctx, invokeOp)
}

// RaiseDispute invokes DisputeRegistry.raise_dispute on-chain.
func (c *SorobanClient) RaiseDispute(ctx context.Context, params RaiseDisputeParams) (txHash, disputeID string, err error) {
	now := time.Now().UTC()
	disputeID = DeriveDisputeID(params.ContractID, params.WorkerIDHash, now)

	disputeIDBytes, _ := hex.DecodeString(disputeID)
	contractIDBytes, _ := hex.DecodeString(params.ContractID)
	workerIDBytes, _ := hex.DecodeString(params.WorkerIDHash)
	evidenceHashBytes, _ := hex.DecodeString(params.EvidenceHash)

	// Fetch employer address from contract registry (needed for per-employer index)
	// In production: query the DB mirror; skip on-chain lookup for performance
	employerAddr := os.Getenv("STELLAR_ADMIN_PUBLIC") // fallback for now

	invokeOp := txnbuild.InvokeHostFunction{
		HostFunction: xdr.HostFunction{
			Type: xdr.HostFunctionTypeHostFunctionTypeInvokeContract,
			InvokeContract: &xdr.InvokeContractArgs{
				ContractAddress: contractAddressFromStr(c.contractIDs.DisputeRegistry),
				FunctionName:    "raise_dispute",
				Args: xdr.ScVec{
					scBytes(disputeIDBytes),
					scBytes(contractIDBytes),
					scAddress(employerAddr),
					scBytes(workerIDBytes),
					scSymbol(params.ClaimType),
					scInt128(params.AmountClaimedStroops),
					scString(params.EvidenceCID),
					scBytes(evidenceHashBytes),
				},
			},
		},
	}

	txHash, err = c.submitTransaction(ctx, invokeOp)
	if err != nil {
		return "", "", fmt.Errorf("raising dispute: %w", err)
	}

	return txHash, disputeID, nil
}

// UpdateDisputeStatus calls the appropriate DisputeRegistry transition function.
func (c *SorobanClient) UpdateDisputeStatus(ctx context.Context, disputeID, status string, resolutionCID *string) (string, error) {
	disputeIDBytes, _ := hex.DecodeString(disputeID)

	fnName := disputeStatusToFunctionName(status)
	if fnName == "" {
		return "", fmt.Errorf("unknown dispute status: %s", status)
	}

	args := xdr.ScVec{scBytes(disputeIDBytes)}
	if resolutionCID != nil {
		args = append(args, scOptionSome(scString(*resolutionCID)))
	} else if statusNeedsResolutionArg(status) {
		args = append(args, scOptionNone())
	}

	invokeOp := txnbuild.InvokeHostFunction{
		HostFunction: xdr.HostFunction{
			Type: xdr.HostFunctionTypeHostFunctionTypeInvokeContract,
			InvokeContract: &xdr.InvokeContractArgs{
				ContractAddress: contractAddressFromStr(c.contractIDs.DisputeRegistry),
				FunctionName:    xdr.ScSymbol(fnName),
				Args:            args,
			},
		},
	}

	return c.submitTransaction(ctx, invokeOp)
}

// GetContractOnChain reads a contract directly from Soroban storage.
func (c *SorobanClient) GetContractOnChain(ctx context.Context, contractID string) (*OnChainContract, error) {
	// Uses Soroban RPC getLedgerEntries to read persistent storage.
	// Real implementation: construct the contract storage key and call RPC.
	// Stubbed here — the DB mirror is used for most queries.
	return nil, fmt.Errorf("not yet implemented — use DB mirror")
}

// ── Internal helpers ──────────────────────────────────────────────────────────

func (c *SorobanClient) submitTransaction(ctx context.Context, op txnbuild.Operation) (string, error) {
	account, err := c.horizon.AccountDetail(horizonclient.AccountRequest{
		AccountID: c.adminKeypair.Address(),
	})
	if err != nil {
		return "", fmt.Errorf("fetching admin account: %w", err)
	}

	tx, err := txnbuild.NewTransaction(txnbuild.TransactionParams{
		SourceAccount:        &account,
		IncrementSequenceNum: true,
		Operations:           []txnbuild.Operation{op},
		BaseFee:              txnbuild.MinBaseFee * 100,
		Preconditions:        txnbuild.Preconditions{TimeBounds: txnbuild.NewTimeout(30)},
	})
	if err != nil {
		return "", fmt.Errorf("building transaction: %w", err)
	}

	tx, err = tx.Sign(c.networkPass, c.adminKeypair)
	if err != nil {
		return "", fmt.Errorf("signing transaction: %w", err)
	}

	txe, err := tx.ToXDR()
	if err != nil {
		return "", fmt.Errorf("serialising transaction: %w", err)
	}

	resp, err := c.horizon.SubmitTransactionWithOptions(
		tx,
		horizonclient.SubmitTxOpts{SkipMemoRequiredCheck: true},
	)
	if err != nil {
		return "", fmt.Errorf("submitting transaction: %w", err)
	}
	_ = txe

	return resp.Hash, nil
}

// ── XDR helpers ───────────────────────────────────────────────────────────────

func contractAddressFromStr(addr string) xdr.ScAddress {
	var contractID xdr.Hash
	b, _ := hex.DecodeString(addr)
	copy(contractID[:], b)
	return xdr.ScAddress{
		Type:       xdr.ScAddressTypeScAddressTypeContract,
		ContractId: &contractID,
	}
}

func scBytes(b []byte) xdr.ScVal {
	v := xdr.ScBytes(b)
	return xdr.ScVal{Type: xdr.ScValTypeScvBytes, Bytes: &v}
}

func scString(s string) xdr.ScVal {
	v := xdr.ScString(s)
	return xdr.ScVal{Type: xdr.ScValTypeScvString, Str: &v}
}

func scSymbol(s string) xdr.ScVal {
	v := xdr.ScSymbol(s)
	return xdr.ScVal{Type: xdr.ScValTypeScvSymbol, Sym: &v}
}

func scUint32(n uint32) xdr.ScVal {
	return xdr.ScVal{Type: xdr.ScValTypeScvU32, U32: &n}
}

func scInt128(n int64) xdr.ScVal {
	hi := xdr.Int64(n >> 63)
	lo := xdr.Uint64(uint64(n))
	parts := xdr.Int128Parts{Hi: hi, Lo: lo}
	return xdr.ScVal{Type: xdr.ScValTypeScvI128, I128: &parts}
}

func scAddress(addr string) xdr.ScVal {
	kp, _ := keypair.ParseAddress(addr)
	var aid xdr.AccountId
	_ = aid.SetAddress(kp.Address())
	scAddr := xdr.ScAddress{Type: xdr.ScAddressTypeScAddressTypeAccount, AccountId: &aid}
	return xdr.ScVal{Type: xdr.ScValTypeScvAddress, Address: &scAddr}
}

func scOptionSome(val xdr.ScVal) xdr.ScVal {
	return val // Soroban Option<T> Some wraps the value directly in args context
}

func scOptionNone() xdr.ScVal {
	return xdr.ScVal{Type: xdr.ScValTypeScvVoid}
}

func derivePaymentID(contractID string, period int) string {
	h := sha256.New()
	h.Write([]byte(fmt.Sprintf("%s:payment:%d", contractID, period)))
	return hex.EncodeToString(h.Sum(nil))
}

func deriveMissedID(contractID string, period int) string {
	h := sha256.New()
	h.Write([]byte(fmt.Sprintf("%s:missed:%d", contractID, period)))
	return hex.EncodeToString(h.Sum(nil))
}

func disputeStatusToFunctionName(status string) string {
	m := map[string]string{
		"UnderReview":            "assign_reviewer",
		"ResolvedWorkerFavour":   "resolve_worker_favour",
		"ResolvedEmployerFavour": "resolve_employer_favour",
		"ResolvedSettled":        "resolve_settled",
		"EscalatedToRegulator":   "escalate",
		"Withdrawn":              "withdraw",
	}
	return m[status]
}

func statusNeedsResolutionArg(status string) bool {
	switch status {
	case "ResolvedWorkerFavour", "ResolvedEmployerFavour", "ResolvedSettled":
		return true
	}
	return false
}
