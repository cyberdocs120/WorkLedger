package stellar

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/stellar/go/clients/horizonclient"
	"github.com/stellar/go/keypair"
	"github.com/stellar/go/network"
	"github.com/stellar/go/strkey"
	"github.com/stellar/go/txnbuild"
	"github.com/stellar/go/xdr"
	"go.uber.org/zap"
)

// SorobanClient is the production implementation of Client.
// It uses Horizon for account sequence lookup and Soroban JSON-RPC
// (simulateTransaction -> sendTransaction -> getTransaction -> getLedgerEntries)
// for smart-contract invocations and state verification.
type SorobanClient struct {
	log          *zap.Logger
	horizon      *horizonclient.Client
	rpc          *SorobanRPCClient
	networkPass  string
	adminKeypair *keypair.Full
	contractIDs  ContractIDs
}

// ContractIDs holds the deployed Soroban contract addresses (C... StrKey).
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

	rpcURL := os.Getenv("SOROBAN_RPC_URL")
	if rpcURL == "" {
		rpcURL = "https://soroban-testnet.stellar.org"
	}

	return &SorobanClient{
		log:          log,
		horizon:      hClient,
		rpc:          NewSorobanRPCClient(rpcURL),
		networkPass:  networkPass,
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
	contractID, invokeOp, err := c.buildCommitContractOp(params)
	if err != nil {
		return "", "", err
	}
	txHash, err = c.submitTransaction(ctx, invokeOp)
	if err != nil {
		return "", "", fmt.Errorf("committing contract: %w", err)
	}
	return txHash, contractID, nil
}

// PrepareCommitContractTx builds and simulates a ContractRegistry.commit_contract
// transaction for the employer's Stellar account (e.g. Varial/Freighter or MetaMask),
// returning the assembled unsigned XDR (with SorobanData footprint & resource fee)
// so the employer can sign in-browser without exposing private keys to the backend.
func (c *SorobanClient) PrepareCommitContractTx(ctx context.Context, params CommitContractParams) (unsignedXDR, contractID string, err error) {
	contractID, invokeOp, err := c.buildCommitContractOp(params)
	if err != nil {
		return "", "", err
	}
	assembledTx, err := c.assembleTransaction(ctx, params.EmployerAddress, invokeOp)
	if err != nil {
		return "", "", fmt.Errorf("preparing commit_contract tx: %w", err)
	}
	unsignedXDR, err = assembledTx.Base64()
	if err != nil {
		return "", "", fmt.Errorf("encoding prepared tx: %w", err)
	}
	return unsignedXDR, contractID, nil
}

// SubmitSignedTx submits a browser-signed Soroban transaction (e.g. from Varial or MetaMask)
// to Soroban RPC and waits for finality.
func (c *SorobanClient) SubmitSignedTx(ctx context.Context, signedXDR string) (string, error) {
	sendRes, err := c.rpc.SendTransaction(ctx, signedXDR)
	if err != nil {
		return "", fmt.Errorf("sending signed tx: %w", err)
	}
	return c.waitForFinality(ctx, sendRes.Hash)
}

func (c *SorobanClient) buildCommitContractOp(params CommitContractParams) (string, *txnbuild.InvokeHostFunction, error) {
	now := time.Now().UTC()
	contractID := DeriveContractID(params.EmployerAddress, params.WorkerIDHash, now)

	c.log.Info("building commit_contract op",
		zap.String("contractId", contractID),
		zap.String("employer", params.EmployerAddress),
	)

	contractAddr, err := contractAddressFromStr(c.contractIDs.ContractRegistry)
	if err != nil {
		return "", nil, fmt.Errorf("invalid CONTRACT_REGISTRY_ID: %w", err)
	}
	contractIDBytes, err := hex.DecodeString(contractID)
	if err != nil {
		return "", nil, fmt.Errorf("invalid contract ID hex: %w", err)
	}
	termsHashBytes, err := hex.DecodeString(params.TermsHash)
	if err != nil {
		return "", nil, fmt.Errorf("invalid terms hash hex: %w", err)
	}
	workerIDHashBytes, err := hex.DecodeString(params.WorkerIDHash)
	if err != nil {
		return "", nil, fmt.Errorf("invalid worker ID hash hex: %w", err)
	}
	empAddrVal, err := scAddress(params.EmployerAddress)
	if err != nil {
		return "", nil, fmt.Errorf("invalid employer address: %w", err)
	}

	invokeOp := &txnbuild.InvokeHostFunction{
		HostFunction: xdr.HostFunction{
			Type: xdr.HostFunctionTypeHostFunctionTypeInvokeContract,
			InvokeContract: &xdr.InvokeContractArgs{
				ContractAddress: contractAddr,
				FunctionName:    "commit_contract",
				Args: xdr.ScVec{
					scBytes(contractIDBytes),
					empAddrVal,
					scBytes(workerIDHashBytes),
					scBytes([]byte(params.TermsCID)),
					scBytes(termsHashBytes),
					scEnum(params.JobCategory),
					scBytes([]byte(params.DestinationCountry)),
					scInt128(params.MonthlySalaryStroops),
					scUint32(uint32(params.DurationMonths)),
				},
			},
		},
	}
	return contractID, invokeOp, nil
}

// WorkerAcknowledge invokes ContractRegistry.worker_acknowledge on-chain.
func (c *SorobanClient) WorkerAcknowledge(ctx context.Context, contractID string) (string, error) {
	contractAddr, err := contractAddressFromStr(c.contractIDs.ContractRegistry)
	if err != nil {
		return "", fmt.Errorf("invalid CONTRACT_REGISTRY_ID: %w", err)
	}
	contractIDBytes, err := hex.DecodeString(contractID)
	if err != nil {
		return "", fmt.Errorf("invalid contract ID: %w", err)
	}

	invokeOp := txnbuild.InvokeHostFunction{
		HostFunction: xdr.HostFunction{
			Type: xdr.HostFunctionTypeHostFunctionTypeInvokeContract,
			InvokeContract: &xdr.InvokeContractArgs{
				ContractAddress: contractAddr,
				FunctionName:    "worker_acknowledge",
				Args:            xdr.ScVec{scBytes(contractIDBytes)},
			},
		},
	}

	return c.submitTransaction(ctx, &invokeOp)
}

// WorkerAcknowledgeSigned invokes ContractRegistry.worker_acknowledge_signed on-chain,
// submitting the worker's PIN-derived Ed25519 signature for on-chain ed25519_verify.
func (c *SorobanClient) WorkerAcknowledgeSigned(ctx context.Context, contractID string, workerPubKey, signature []byte) (string, error) {
	contractAddr, err := contractAddressFromStr(c.contractIDs.ContractRegistry)
	if err != nil {
		return "", fmt.Errorf("invalid CONTRACT_REGISTRY_ID: %w", err)
	}
	contractIDBytes, err := hex.DecodeString(contractID)
	if err != nil {
		return "", fmt.Errorf("invalid contract ID: %w", err)
	}
	if len(workerPubKey) != 32 || len(signature) != 64 {
		return "", fmt.Errorf("invalid ed25519 key/signature length")
	}

	invokeOp := txnbuild.InvokeHostFunction{
		HostFunction: xdr.HostFunction{
			Type: xdr.HostFunctionTypeHostFunctionTypeInvokeContract,
			InvokeContract: &xdr.InvokeContractArgs{
				ContractAddress: contractAddr,
				FunctionName:    "worker_acknowledge_signed",
				Args: xdr.ScVec{
					scBytes(contractIDBytes),
					scBytes(workerPubKey),
					scBytes(signature),
				},
			},
		},
	}

	return c.submitTransaction(ctx, &invokeOp)
}

// RecordPayment invokes PayrollLedger.record_payment on-chain.
func (c *SorobanClient) RecordPayment(ctx context.Context, params RecordPaymentParams) (string, error) {
	contractAddr, err := contractAddressFromStr(c.contractIDs.PayrollLedger)
	if err != nil {
		return "", fmt.Errorf("invalid PAYROLL_LEDGER_ID: %w", err)
	}
	paymentID := derivePaymentID(params.ContractID, params.Period)
	paymentIDBytes, err := hex.DecodeString(paymentID)
	if err != nil {
		return "", fmt.Errorf("invalid payment ID: %w", err)
	}
	contractIDBytes, err := hex.DecodeString(params.ContractID)
	if err != nil {
		return "", fmt.Errorf("invalid contract ID: %w", err)
	}

	invokeOp := txnbuild.InvokeHostFunction{
		HostFunction: xdr.HostFunction{
			Type: xdr.HostFunctionTypeHostFunctionTypeInvokeContract,
			InvokeContract: &xdr.InvokeContractArgs{
				ContractAddress: contractAddr,
				FunctionName:    "record_payment",
				Args: xdr.ScVec{
					scBytes(paymentIDBytes),
					scBytes(contractIDBytes),
					scUint32(uint32(params.Period)),
					scInt128(params.AmountPaidStroops),
					scInt128(params.AmountContracted),
					scBytes([]byte(params.StellarTxHash)),
				},
			},
		},
	}

	return c.submitTransaction(ctx, &invokeOp)
}

// RecordMissedPayment invokes PayrollLedger.record_missed_payment on-chain.
func (c *SorobanClient) RecordMissedPayment(ctx context.Context, params MissedPaymentParams) (string, error) {
	contractAddr, err := contractAddressFromStr(c.contractIDs.PayrollLedger)
	if err != nil {
		return "", fmt.Errorf("invalid PAYROLL_LEDGER_ID: %w", err)
	}
	missedID := deriveMissedID(params.ContractID, params.Period)
	missedIDBytes, err := hex.DecodeString(missedID)
	if err != nil {
		return "", fmt.Errorf("invalid missed ID: %w", err)
	}
	contractIDBytes, err := hex.DecodeString(params.ContractID)
	if err != nil {
		return "", fmt.Errorf("invalid contract ID: %w", err)
	}

	invokeOp := txnbuild.InvokeHostFunction{
		HostFunction: xdr.HostFunction{
			Type: xdr.HostFunctionTypeHostFunctionTypeInvokeContract,
			InvokeContract: &xdr.InvokeContractArgs{
				ContractAddress: contractAddr,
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

	return c.submitTransaction(ctx, &invokeOp)
}

// RaiseDispute invokes DisputeRegistry.raise_dispute on-chain.
func (c *SorobanClient) RaiseDispute(ctx context.Context, params RaiseDisputeParams) (txHash, disputeID string, err error) {
	contractAddr, err := contractAddressFromStr(c.contractIDs.DisputeRegistry)
	if err != nil {
		return "", "", fmt.Errorf("invalid DISPUTE_REGISTRY_ID: %w", err)
	}

	now := time.Now().UTC()
	disputeID = DeriveDisputeID(params.ContractID, params.WorkerIDHash, now)

	disputeIDBytes, err := hex.DecodeString(disputeID)
	if err != nil {
		return "", "", fmt.Errorf("invalid dispute ID: %w", err)
	}
	contractIDBytes, err := hex.DecodeString(params.ContractID)
	if err != nil {
		return "", "", fmt.Errorf("invalid contract ID: %w", err)
	}
	workerIDBytes, err := hex.DecodeString(params.WorkerIDHash)
	if err != nil {
		return "", "", fmt.Errorf("invalid worker ID hash: %w", err)
	}
	evidenceHashBytes, err := hex.DecodeString(params.EvidenceHash)
	if err != nil {
		return "", "", fmt.Errorf("invalid evidence hash: %w", err)
	}

	employerAddr := params.EmployerAddress
	if employerAddr == "" {
		employerAddr = c.adminKeypair.Address()
	}
	empAddrVal, err := scAddress(employerAddr)
	if err != nil {
		return "", "", fmt.Errorf("invalid employer address: %w", err)
	}

	invokeOp := txnbuild.InvokeHostFunction{
		HostFunction: xdr.HostFunction{
			Type: xdr.HostFunctionTypeHostFunctionTypeInvokeContract,
			InvokeContract: &xdr.InvokeContractArgs{
				ContractAddress: contractAddr,
				FunctionName:    "raise_dispute",
				Args: xdr.ScVec{
					scBytes(disputeIDBytes),
					scBytes(contractIDBytes),
					empAddrVal,
					scBytes(workerIDBytes),
					scEnum(params.ClaimType),
					scInt128(params.AmountClaimedStroops),
					scBytes([]byte(params.EvidenceCID)),
					scBytes(evidenceHashBytes),
				},
			},
		},
	}

	txHash, err = c.submitTransaction(ctx, &invokeOp)
	if err != nil {
		return "", "", fmt.Errorf("raising dispute: %w", err)
	}

	return txHash, disputeID, nil
}

// UpdateDisputeStatus calls the appropriate DisputeRegistry transition function.
func (c *SorobanClient) UpdateDisputeStatus(ctx context.Context, disputeID, status string, resolutionCID *string) (string, error) {
	contractAddr, err := contractAddressFromStr(c.contractIDs.DisputeRegistry)
	if err != nil {
		return "", fmt.Errorf("invalid DISPUTE_REGISTRY_ID: %w", err)
	}
	disputeIDBytes, err := hex.DecodeString(disputeID)
	if err != nil {
		return "", fmt.Errorf("invalid dispute ID: %w", err)
	}

	fnName := disputeStatusToFunctionName(status)
	if fnName == "" {
		return "", fmt.Errorf("unknown dispute status: %s", status)
	}

	var args xdr.ScVec
	if status != "Withdrawn" {
		regulatorAddr, err := scAddress(c.adminKeypair.Address())
		if err != nil {
			return "", fmt.Errorf("invalid regulator address: %w", err)
		}
		args = append(args, regulatorAddr)
	}
	args = append(args, scBytes(disputeIDBytes))
	if resolutionCID != nil {
		args = append(args, scBytes([]byte(*resolutionCID)))
	} else if statusNeedsResolutionArg(status) {
		args = append(args, scOptionNone())
	}

	invokeOp := txnbuild.InvokeHostFunction{
		HostFunction: xdr.HostFunction{
			Type: xdr.HostFunctionTypeHostFunctionTypeInvokeContract,
			InvokeContract: &xdr.InvokeContractArgs{
				ContractAddress: contractAddr,
				FunctionName:    xdr.ScSymbol(fnName),
				Args:            args,
			},
		},
	}

	return c.submitTransaction(ctx, &invokeOp)
}

// GetContractOnChain reads a contract directly from Soroban persistent storage
// via getLedgerEntries using DataKey::Contract(contract_id).
func (c *SorobanClient) GetContractOnChain(ctx context.Context, contractID string) (*OnChainContract, error) {
	contractAddr, err := contractAddressFromStr(c.contractIDs.ContractRegistry)
	if err != nil {
		return nil, fmt.Errorf("invalid CONTRACT_REGISTRY_ID: %w", err)
	}
	contractIDBytes, err := hex.DecodeString(contractID)
	if err != nil {
		return nil, fmt.Errorf("invalid contract ID hex: %w", err)
	}

	keyVal := scEnumWithArg("Contract", scBytes(contractIDBytes))
	ledgerKey := xdr.LedgerKey{
		Type: xdr.LedgerEntryTypeContractData,
		ContractData: &xdr.LedgerKeyContractData{
			Contract:   contractAddr,
			Key:        keyVal,
			Durability: xdr.ContractDataDurabilityPersistent,
		},
	}
	keyXDR, err := ledgerKey.MarshalBinary()
	if err != nil {
		return nil, fmt.Errorf("marshaling ledger key: %w", err)
	}

	res, err := c.rpc.GetLedgerEntries(ctx, []string{base64.StdEncoding.EncodeToString(keyXDR)})
	if err != nil {
		return nil, fmt.Errorf("querying ledger entries: %w", err)
	}
	if len(res.Entries) == 0 {
		return nil, fmt.Errorf("contract %s not found on-chain", contractID)
	}

	rawEntry, err := base64.StdEncoding.DecodeString(res.Entries[0].XDR)
	if err != nil {
		return nil, fmt.Errorf("decoding ledger entry base64: %w", err)
	}
	var entryData xdr.LedgerEntryData
	if err := entryData.UnmarshalBinary(rawEntry); err != nil {
		return nil, fmt.Errorf("unmarshaling ledger entry XDR: %w", err)
	}
	if entryData.ContractData == nil || entryData.ContractData.Val.Map == nil || *entryData.ContractData.Val.Map == nil {
		return nil, fmt.Errorf("unexpected contract data XDR format")
	}

	return decodeOnChainContract(contractID, **entryData.ContractData.Val.Map), nil
}

// ── Internal Soroban RPC transaction pipeline ────────────────────────────────

func (c *SorobanClient) submitTransaction(ctx context.Context, op txnbuild.Operation) (string, error) {
	assembledTx, err := c.assembleTransaction(ctx, c.adminKeypair.Address(), op)
	if err != nil {
		return "", err
	}

	signedTx, err := assembledTx.Sign(c.networkPass, c.adminKeypair)
	if err != nil {
		return "", fmt.Errorf("signing transaction: %w", err)
	}
	signedB64, err := signedTx.Base64()
	if err != nil {
		return "", fmt.Errorf("encoding signed tx: %w", err)
	}

	return c.SubmitSignedTx(ctx, signedB64)
}

func (c *SorobanClient) assembleTransaction(ctx context.Context, sourceAccountID string, op txnbuild.Operation) (*txnbuild.Transaction, error) {
	account, err := c.horizon.AccountDetail(horizonclient.AccountRequest{
		AccountID: sourceAccountID,
	})
	if err != nil {
		return nil, fmt.Errorf("fetching account %s: %w", sourceAccountID, err)
	}

	tx, err := txnbuild.NewTransaction(txnbuild.TransactionParams{
		SourceAccount:        &account,
		IncrementSequenceNum: true,
		Operations:           []txnbuild.Operation{op},
		BaseFee:              txnbuild.MinBaseFee,
		Preconditions:        txnbuild.Preconditions{TimeBounds: txnbuild.NewTimeout(30)},
	})
	if err != nil {
		return nil, fmt.Errorf("building transaction: %w", err)
	}

	unsignedB64, err := tx.Base64()
	if err != nil {
		return nil, fmt.Errorf("encoding unsigned tx: %w", err)
	}

	sim, err := c.rpc.SimulateTransaction(ctx, unsignedB64)
	if err != nil {
		return nil, fmt.Errorf("simulating transaction: %w", err)
	}

	rawData, err := base64.StdEncoding.DecodeString(sim.TransactionData)
	if err != nil {
		return nil, fmt.Errorf("decoding simulation transactionData: %w", err)
	}
	var sorobanData xdr.SorobanTransactionData
	if err := sorobanData.UnmarshalBinary(rawData); err != nil {
		return nil, fmt.Errorf("unmarshaling SorobanTransactionData: %w", err)
	}

	resourceFee, err := strconv.ParseInt(sim.MinResourceFee, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("parsing minResourceFee %q: %w", sim.MinResourceFee, err)
	}

	env := tx.ToXDR()
	if env.V1 != nil {
		env.V1.Tx.Ext = xdr.TransactionExt{
			V:           1,
			SorobanData: &sorobanData,
		}
		env.V1.Tx.Fee += xdr.Uint32(resourceFee)
	}
	envBytes, err := env.MarshalBinary()
	if err != nil {
		return nil, fmt.Errorf("marshaling transaction with SorobanData: %w", err)
	}
	genericTx, err := txnbuild.TransactionFromXDR(base64.StdEncoding.EncodeToString(envBytes))
	if err != nil {
		return nil, fmt.Errorf("rebuilding transaction with SorobanData: %w", err)
	}
	assembledTx, ok := genericTx.Transaction()
	if !ok {
		return nil, fmt.Errorf("expected non-fee-bump transaction")
	}
	return assembledTx, nil
}

func (c *SorobanClient) waitForFinality(ctx context.Context, hash string) (string, error) {
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		res, err := c.rpc.GetTransaction(ctx, hash)
		if err == nil {
			switch res.Status {
			case "SUCCESS":
				return hash, nil
			case "FAILED":
				return hash, fmt.Errorf("transaction %s failed on-chain: %s", hash, res.ResultXDR)
			}
		}
		select {
		case <-ctx.Done():
			return hash, ctx.Err()
		case <-time.After(1 * time.Second):
		}
	}
	return hash, nil
}

// ── XDR & StrKey helpers ──────────────────────────────────────────────────────

func contractAddressFromStr(addr string) (xdr.ScAddress, error) {
	raw, err := strkey.Decode(strkey.VersionByteContract, addr)
	if err != nil {
		return xdr.ScAddress{}, fmt.Errorf("decoding contract strkey %q: %w", addr, err)
	}
	var contractID xdr.ContractId
	copy(contractID[:], raw)
	return xdr.ScAddress{
		Type:       xdr.ScAddressTypeScAddressTypeContract,
		ContractId: &contractID,
	}, nil
}

func scBytes(b []byte) xdr.ScVal {
	v := xdr.ScBytes(b)
	return xdr.ScVal{Type: xdr.ScValTypeScvBytes, Bytes: &v}
}

func scSymbol(s string) xdr.ScVal {
	v := xdr.ScSymbol(s)
	return xdr.ScVal{Type: xdr.ScValTypeScvSymbol, Sym: &v}
}

// scEnum encodes a Rust unit enum variant as ScVec([ScSymbol(variant)]).
func scEnum(variant string) xdr.ScVal {
	vec := xdr.ScVec{scSymbol(variant)}
	ptr := &vec
	return xdr.ScVal{Type: xdr.ScValTypeScvVec, Vec: &ptr}
}

// scEnumWithArg encodes a Rust tuple enum variant as ScVec([ScSymbol(variant), arg]).
func scEnumWithArg(variant string, arg xdr.ScVal) xdr.ScVal {
	vec := xdr.ScVec{scSymbol(variant), arg}
	ptr := &vec
	return xdr.ScVal{Type: xdr.ScValTypeScvVec, Vec: &ptr}
}

func scUint32(n uint32) xdr.ScVal {
	v := xdr.Uint32(n)
	return xdr.ScVal{Type: xdr.ScValTypeScvU32, U32: &v}
}

func scInt128(n int64) xdr.ScVal {
	hi := xdr.Int64(n >> 63)
	lo := xdr.Uint64(uint64(n))
	parts := xdr.Int128Parts{Hi: hi, Lo: lo}
	return xdr.ScVal{Type: xdr.ScValTypeScvI128, I128: &parts}
}

func scAddress(addr string) (xdr.ScVal, error) {
	kp, err := keypair.ParseAddress(addr)
	if err != nil {
		return xdr.ScVal{}, fmt.Errorf("parsing stellar address %q: %w", addr, err)
	}
	var aid xdr.AccountId
	if err := aid.SetAddress(kp.Address()); err != nil {
		return xdr.ScVal{}, err
	}
	scAddr := xdr.ScAddress{Type: xdr.ScAddressTypeScAddressTypeAccount, AccountId: &aid}
	return xdr.ScVal{Type: xdr.ScValTypeScvAddress, Address: &scAddr}, nil
}

func scOptionNone() xdr.ScVal {
	return xdr.ScVal{Type: xdr.ScValTypeScvVoid}
}

func decodeOnChainContract(contractID string, entries xdr.ScMap) *OnChainContract {
	out := &OnChainContract{ContractID: contractID}
	for _, entry := range entries {
		if entry.Key.Sym == nil {
			continue
		}
		switch string(*entry.Key.Sym) {
		case "employer":
			if entry.Val.Address != nil && entry.Val.Address.AccountId != nil {
				out.EmployerAddress = entry.Val.Address.AccountId.Address()
			}
		case "worker_id_hash":
			if entry.Val.Bytes != nil {
				out.WorkerIDHash = hex.EncodeToString(*entry.Val.Bytes)
			}
		case "terms_hash":
			if entry.Val.Bytes != nil {
				out.TermsHash = hex.EncodeToString(*entry.Val.Bytes)
			}
		case "monthly_salary_stroops":
			if entry.Val.I128 != nil {
				out.MonthlySalaryStroops = int64(entry.Val.I128.Lo)
			}
		case "duration_months":
			if entry.Val.U32 != nil {
				out.DurationMonths = int(*entry.Val.U32)
			}
		case "committed_at":
			if entry.Val.U64 != nil {
				out.CommittedAt = time.Unix(int64(*entry.Val.U64), 0).UTC()
			}
		case "status":
			if entry.Val.Vec != nil && *entry.Val.Vec != nil && len(**entry.Val.Vec) > 0 {
				if sym := (**entry.Val.Vec)[0].Sym; sym != nil {
					out.Status = string(*sym)
				}
			}
		}
	}
	return out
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
