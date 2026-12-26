package stellar

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync/atomic"
	"time"
)

// SorobanRPCClient is a lightweight JSON-RPC 2.0 client for Stellar Soroban RPC.
// It implements the core methods required for real Soroban transaction assembly,
// ledger state queries, and event streaming.
type SorobanRPCClient struct {
	rpcURL     string
	httpClient *http.Client
	reqID      atomic.Uint64
}

func NewSorobanRPCClient(rpcURL string) *SorobanRPCClient {
	if rpcURL == "" {
		rpcURL = "https://soroban-testnet.stellar.org"
	}
	return &SorobanRPCClient{
		rpcURL: rpcURL,
		httpClient: &http.Client{
			Timeout: 20 * time.Second,
		},
	}
}

type jsonRPCRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      uint64 `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type jsonRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      uint64          `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *jsonRPCError   `json:"error,omitempty"`
}

type jsonRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// ── simulateTransaction ──────────────────────────────────────────────────────

type SimulateTxResult struct {
	TransactionData string `json:"transactionData"`
	MinResourceFee  string `json:"minResourceFee"`
	LatestLedger    uint32 `json:"latestLedger"`
	Error           string `json:"error,omitempty"`
	Results         []struct {
		Auth []string `json:"auth,omitempty"`
		XDR  string   `json:"xdr,omitempty"`
	} `json:"results,omitempty"`
}

func (c *SorobanRPCClient) SimulateTransaction(ctx context.Context, txXDRBase64 string) (*SimulateTxResult, error) {
	var res SimulateTxResult
	err := c.call(ctx, "simulateTransaction", map[string]any{
		"transaction": txXDRBase64,
	}, &res)
	if err != nil {
		return nil, err
	}
	if res.Error != "" {
		return &res, fmt.Errorf("soroban simulation error: %s", res.Error)
	}
	return &res, nil
}

// ── sendTransaction ──────────────────────────────────────────────────────────

type SendTxResult struct {
	Hash           string `json:"hash"`
	Status         string `json:"status"` // PENDING, DUPLICATE, TRY_AGAIN_LATER, ERROR
	ErrorResultXDR string `json:"errorResultXdr,omitempty"`
	LatestLedger   uint32 `json:"latestLedger"`
}

func (c *SorobanRPCClient) SendTransaction(ctx context.Context, txXDRBase64 string) (*SendTxResult, error) {
	var res SendTxResult
	err := c.call(ctx, "sendTransaction", map[string]any{
		"transaction": txXDRBase64,
	}, &res)
	if err != nil {
		return nil, err
	}
	if res.Status == "ERROR" {
		return &res, fmt.Errorf("sendTransaction failed (%s): %s", res.Status, res.ErrorResultXDR)
	}
	return &res, nil
}

// ── getTransaction ───────────────────────────────────────────────────────────

type GetTxResult struct {
	Status          string `json:"status"` // SUCCESS, FAILED, NOT_FOUND
	LatestLedger    uint32 `json:"latestLedger"`
	Ledger          uint32 `json:"ledger,omitempty"`
	ResultXDR       string `json:"resultXdr,omitempty"`
	ResultMetaXDR   string `json:"resultMetaXdr,omitempty"`
	EnvelopeXDR     string `json:"envelopeXdr,omitempty"`
}

func (c *SorobanRPCClient) GetTransaction(ctx context.Context, hash string) (*GetTxResult, error) {
	var res GetTxResult
	err := c.call(ctx, "getTransaction", map[string]any{
		"hash": hash,
	}, &res)
	if err != nil {
		return nil, err
	}
	return &res, nil
}

// ── getLedgerEntries ─────────────────────────────────────────────────────────

type LedgerEntryResult struct {
	Key                string `json:"key"`
	XDR                string `json:"xdr"`
	LastModifiedLedger uint32 `json:"lastModifiedLedgerSeq"`
	LiveUntilLedger    uint32 `json:"liveUntilLedgerSeq,omitempty"`
}

type GetLedgerEntriesResult struct {
	Entries      []LedgerEntryResult `json:"entries"`
	LatestLedger uint32              `json:"latestLedger"`
}

func (c *SorobanRPCClient) GetLedgerEntries(ctx context.Context, keysBase64 []string) (*GetLedgerEntriesResult, error) {
	var res GetLedgerEntriesResult
	err := c.call(ctx, "getLedgerEntries", map[string]any{
		"keys": keysBase64,
	}, &res)
	if err != nil {
		return nil, err
	}
	return &res, nil
}

// ── getEvents ────────────────────────────────────────────────────────────────

type RPCEvent struct {
	Type                     string   `json:"type"`
	Ledger                   uint32   `json:"ledger"`
	LedgerClosedAt           string   `json:"ledgerClosedAt"`
	ContractID               string   `json:"contractId"`
	ID                       string   `json:"id"`
	PagingToken              string   `json:"pagingToken"`
	Topic                    []string `json:"topic"` // base64 XDR ScVal
	Value                    string   `json:"value"` // base64 XDR ScVal
	InSuccessfulContractCall bool     `json:"inSuccessfulContractCall"`
}

type GetEventsResult struct {
	Events       []RPCEvent `json:"events"`
	LatestLedger uint32     `json:"latestLedger"`
	Cursor       string     `json:"cursor,omitempty"`
}

func (c *SorobanRPCClient) GetEvents(
	ctx context.Context,
	startLedger uint32,
	contractIDs []string,
	cursor string,
	limit int,
) (*GetEventsResult, error) {
	params := map[string]any{
		"filters": []map[string]any{
			{
				"type":        "contract",
				"contractIds": contractIDs,
			},
		},
	}
	if cursor != "" {
		params["pagination"] = map[string]any{
			"cursor": cursor,
			"limit":  limit,
		}
	} else {
		params["startLedger"] = startLedger
		if limit > 0 {
			params["pagination"] = map[string]any{
				"limit": limit,
			}
		}
	}

	var res GetEventsResult
	if err := c.call(ctx, "getEvents", params, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

// ── internal JSON-RPC transport ──────────────────────────────────────────────

func (c *SorobanRPCClient) call(ctx context.Context, method string, params any, out any) error {
	reqBody := jsonRPCRequest{
		JSONRPC: "2.0",
		ID:      c.reqID.Add(1),
		Method:  method,
		Params:  params,
	}
	raw, err := json.Marshal(reqBody)
	if err != nil {
		return fmt.Errorf("marshaling rpc request %s: %w", method, err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.rpcURL, bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("creating rpc request %s: %w", method, err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return fmt.Errorf("calling soroban rpc %s: %w", method, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("reading soroban rpc response %s: %w", method, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("soroban rpc %s HTTP %d: %s", method, resp.StatusCode, string(body))
	}

	var rpcResp jsonRPCResponse
	if err := json.Unmarshal(body, &rpcResp); err != nil {
		return fmt.Errorf("decoding soroban rpc response %s: %w", method, err)
	}
	if rpcResp.Error != nil {
		return fmt.Errorf("soroban rpc %s error %d: %s", method, rpcResp.Error.Code, rpcResp.Error.Message)
	}
	if out != nil && len(rpcResp.Result) > 0 {
		if err := json.Unmarshal(rpcResp.Result, out); err != nil {
			return fmt.Errorf("decoding soroban rpc result %s: %w", method, err)
		}
	}
	return nil
}
