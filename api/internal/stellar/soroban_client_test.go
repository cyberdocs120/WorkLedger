package stellar

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stellar/go/strkey"
	"github.com/stellar/go/xdr"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestContractAddressFromStr(t *testing.T) {
	raw := make([]byte, 32)
	for i := range raw {
		raw[i] = byte(i + 1)
	}
	encoded, err := strkey.Encode(strkey.VersionByteContract, raw)
	require.NoError(t, err)

	scAddr, err := contractAddressFromStr(encoded)
	require.NoError(t, err)
	require.Equal(t, xdr.ScAddressTypeScAddressTypeContract, scAddr.Type)
	require.Equal(t, raw, (*scAddr.ContractId)[:])

	_, err = contractAddressFromStr("not-a-strkey")
	require.Error(t, err)
}

func TestScEnumEncoding(t *testing.T) {
	val := scEnum("DomesticWork")
	require.Equal(t, xdr.ScValTypeScvVec, val.Type)
	require.Len(t, **val.Vec, 1)
	require.Equal(t, xdr.ScSymbol("DomesticWork"), *(**val.Vec)[0].Sym)
}

func TestDecodeRPCEvent(t *testing.T) {
	topic0, err := scSymbol("COMMIT").MarshalBinary()
	require.NoError(t, err)

	contractID := make([]byte, 32)
	contractID[0] = 0xAB
	contractID[31] = 0xCD
	topic1, err := scBytes(contractID).MarshalBinary()
	require.NoError(t, err)

	ev := RPCEvent{
		ContractID:               "CAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAABSC4",
		Ledger:                   12345,
		LedgerClosedAt:           "2026-12-26T15:00:00Z",
		InSuccessfulContractCall: true,
		Topic: []string{
			base64.StdEncoding.EncodeToString(topic0),
			base64.StdEncoding.EncodeToString(topic1),
		},
	}

	parsed := decodeRPCEvent(ev)
	require.Equal(t, "COMMIT", parsed.EventType)
	require.Equal(t, hex.EncodeToString(contractID), parsed.ContractID)
	require.Equal(t, uint32(12345), parsed.Ledger)
}

func TestLedgerStreamerPollWithMockRPC(t *testing.T) {
	topic0, err := scSymbol("PAID").MarshalBinary()
	require.NoError(t, err)
	contractID := make([]byte, 32)
	contractID[0] = 0x11
	topic1, err := scBytes(contractID).MarshalBinary()
	require.NoError(t, err)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req jsonRPCRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		require.Equal(t, "getEvents", req.Method)

		resp := map[string]any{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"result": GetEventsResult{
				LatestLedger: 500,
				Cursor:       "500-1",
				Events: []RPCEvent{
					{
						ContractID:               "CAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAABSC4",
						Ledger:                   499,
						InSuccessfulContractCall: true,
						PagingToken:              "499-1",
						Topic: []string{
							base64.StdEncoding.EncodeToString(topic0),
							base64.StdEncoding.EncodeToString(topic1),
						},
					},
				},
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	streamer := NewLedgerStreamer(zap.NewNop(), srv.URL, []string{"CAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAABSC4"}, 490)
	var received []LedgerEvent
	streamer.On("PAID", func(_ context.Context, ev LedgerEvent) error {
		received = append(received, ev)
		return nil
	})

	require.NoError(t, streamer.poll(context.Background()))
	require.Len(t, received, 1)
	require.Equal(t, "PAID", received[0].EventType)
	require.Equal(t, uint32(500), streamer.lastLedgerSeq)
	require.Equal(t, "500-1", streamer.cursor)
}

func TestDeriveIDsDeterministic(t *testing.T) {
	ts := time.Unix(1700000000, 0).UTC()
	id1 := DeriveContractID("GABC", "deadbeef", ts)
	id2 := DeriveContractID("GABC", "deadbeef", ts)
	require.Equal(t, id1, id2)
	require.Len(t, id1, 64)
}
