package indexer

import (
	"bytes"
	"context"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/polaiLabs/polai-backend/internal/models"
	"github.com/polaiLabs/polai-backend/internal/store"
)

// Test helper XDR encoders mirroring Stellar Soroban XDR specification.
func xdrUint32(w *bytes.Buffer, v uint32) {
	_ = binary.Write(w, binary.BigEndian, v)
}

func xdrUint64(w *bytes.Buffer, v uint64) {
	_ = binary.Write(w, binary.BigEndian, v)
}

func xdrOpaque(w *bytes.Buffer, b []byte) {
	xdrUint32(w, uint32(len(b)))
	w.Write(b)
	if pad := (4 - (len(b) % 4)) % 4; pad > 0 {
		w.Write(make([]byte, pad))
	}
}

func encSymbol(s string) string {
	var b bytes.Buffer
	xdrUint32(&b, scvSymbol)
	xdrOpaque(&b, []byte(s))
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

func encStringBytes(s string) []byte {
	var b bytes.Buffer
	xdrUint32(&b, scvString)
	xdrOpaque(&b, []byte(s))
	return b.Bytes()
}

func encU32Bytes(v uint32) []byte {
	var b bytes.Buffer
	xdrUint32(&b, scvU32)
	xdrUint32(&b, v)
	return b.Bytes()
}

func encU64Bytes(v uint64) []byte {
	var b bytes.Buffer
	xdrUint32(&b, scvU64)
	xdrUint64(&b, v)
	return b.Bytes()
}

func encI128Bytes(amount int64) []byte {
	var b bytes.Buffer
	xdrUint32(&b, scvI128)
	var hi uint64
	if amount < 0 {
		hi = ^uint64(0)
	}
	xdrUint64(&b, hi)
	xdrUint64(&b, uint64(amount))
	return b.Bytes()
}

func decodeAccountPayload(t *testing.T, addr string) []byte {
	t.Helper()
	raw, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(addr)
	if err != nil || len(raw) != 35 {
		t.Fatalf("invalid test strkey %s: %v", addr, err)
	}
	return raw[1:33]
}

func encAccountBytes(t *testing.T, addr string) []byte {
	t.Helper()
	var b bytes.Buffer
	xdrUint32(&b, scvAddress)
	xdrUint32(&b, scAddrAccount)
	xdrUint32(&b, 0) // PUBLIC_KEY_TYPE_ED25519
	b.Write(decodeAccountPayload(t, addr))
	return b.Bytes()
}

func encVec(items ...[]byte) string {
	var b bytes.Buffer
	xdrUint32(&b, scvVec)
	xdrUint32(&b, 1) // present = true
	xdrUint32(&b, uint32(len(items)))
	for _, item := range items {
		b.Write(item)
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

func TestXDRStrKeyRoundTrip(t *testing.T) {
	expectedAccount := "GCBC42NQP56ZHPWYFR3GRET2B4ATHMK3UJPVP7ETVHJ73XFJVNEB24PM"
	b64 := base64.StdEncoding.EncodeToString(encAccountBytes(t, expectedAccount))
	decoded, err := DecodeScValBase64(b64)
	if err != nil {
		t.Fatalf("failed to decode address ScVal: %v", err)
	}
	if decoded.Address != expectedAccount {
		t.Fatalf("expected %s, got %s", expectedAccount, decoded.Address)
	}

	expectedContract := "CALWZ24CPYSPTZ3ID2LTDLBQWDJBUUL4UG4E77M6ZU4GAL7AYD67NZZP"
	var cbuf bytes.Buffer
	xdrUint32(&cbuf, scvAddress)
	xdrUint32(&cbuf, scAddrContract)
	cbuf.Write(decodeAccountPayload(t, expectedContract))
	decodedContract, err := DecodeScValBase64(base64.StdEncoding.EncodeToString(cbuf.Bytes()))
	if err != nil {
		t.Fatalf("failed to decode contract ScVal: %v", err)
	}
	if decodedContract.Address != expectedContract {
		t.Fatalf("expected %s, got %s", expectedContract, decodedContract.Address)
	}
}

func TestXDR_StellarSDKVectors(t *testing.T) {
	// Vectors generated directly with @stellar/stellar-sdk v17 nativeToScVal / Address.toScVal
	sym, err := DecodeScValBase64("AAAADwAAAAdta3RfbmV3AA==")
	if err != nil || sym.Str != "mkt_new" {
		t.Fatalf("symbol vector mismatch: %+v err=%v", sym, err)
	}

	u64v, err := DecodeScValBase64("AAAABQAAAAAAAAAq")
	if err != nil || u64v.U64 != 42 {
		t.Fatalf("u64 vector mismatch: %+v err=%v", u64v, err)
	}

	u32v, err := DecodeScValBase64("AAAAAwAAAAE=")
	if err != nil || u32v.U32 != 1 {
		t.Fatalf("u32 vector mismatch: %+v err=%v", u32v, err)
	}

	i128v, err := DecodeScValBase64("AAAACgAAAAAAAAAAAAAAAB3NZQA=")
	if err != nil {
		t.Fatalf("i128 decode error: %v", err)
	}
	amt, err := i128v.Int64Amount()
	if err != nil || amt != 500000000 {
		t.Fatalf("i128 vector mismatch: %d err=%v", amt, err)
	}

	acct, err := DecodeScValBase64("AAAAEgAAAAAAAAAAgi5psH99k77YLHZoknoPATOxW6JfV/yTqdP93KmrSB0=")
	if err != nil || acct.Address != "GCBC42NQP56ZHPWYFR3GRET2B4ATHMK3UJPVP7ETVHJ73XFJVNEB24PM" {
		t.Fatalf("account address vector mismatch: %+v err=%v", acct, err)
	}

	contract, err := DecodeScValBase64("AAAAEgAAAAHXkotywnA8z+r365/0701QSlWouXn8m0UOoshCtNHOYQ==")
	if err != nil || contract.Address != "CDLZFC3SYJYDZT7K67VZ75HPJVIEUVNIXF47ZG2FB2RMQQVU2HHGCYSC" {
		t.Fatalf("contract address vector mismatch: %+v err=%v", contract, err)
	}

	strv, err := DecodeScValBase64("AAAADgAAAAtoZWxsbyB3b3JsZAA=")
	if err != nil || strv.Str != "hello world" {
		t.Fatalf("string vector mismatch: %+v err=%v", strv, err)
	}
}

func TestSorobanIndexer_SyncLifecycle(t *testing.T) {
	creator := "GCBC42NQP56ZHPWYFR3GRET2B4ATHMK3UJPVP7ETVHJ73XFJVNEB24PM"
	bettor := "GA5ZSEJYB37JRC5AVCIA5MOP4RHTM335X2KGX3IHOJAPP5RE34K4KZVN"
	deadline := uint64(time.Now().Add(72 * time.Hour).Unix())
	okFlag := true

	events := []rpcEvent{
		{
			ID:                     "ev-1",
			Ledger:                 1001,
			ContractID:             "CTEST",
			Topic:                  []string{encSymbol("mkt_new"), base64.StdEncoding.EncodeToString(encU64Bytes(42))},
			Value:                  encVec(encAccountBytes(t, creator), encAccountBytes(t, creator), encStringBytes("Will Soroban ship escrow?"), encStringBytes("On-chain escrow test"), encU64Bytes(deadline)),
			TxHash:                 "tx-create-42",
			InSuccessfulContractFn: &okFlag,
		},
		{
			ID:                     "ev-2",
			Ledger:                 1002,
			ContractID:             "CTEST",
			Topic:                  []string{encSymbol("bet_new"), base64.StdEncoding.EncodeToString(encU64Bytes(42)), base64.StdEncoding.EncodeToString(encAccountBytes(t, bettor))},
			Value:                  encVec(encU32Bytes(1), encI128Bytes(500000000)),
			TxHash:                 "tx-bet-42-1",
			InSuccessfulContractFn: &okFlag,
		},
		{
			ID:                     "ev-3",
			Ledger:                 1003,
			ContractID:             "CTEST",
			Topic:                  []string{encSymbol("mkt_res"), base64.StdEncoding.EncodeToString(encU64Bytes(42))},
			Value:                  base64.StdEncoding.EncodeToString(encU32Bytes(1)),
			TxHash:                 "tx-res-42",
			InSuccessfulContractFn: &okFlag,
		},
		{
			ID:                     "ev-4",
			Ledger:                 1004,
			ContractID:             "CTEST",
			Topic:                  []string{encSymbol("mkt_clm"), base64.StdEncoding.EncodeToString(encU64Bytes(42)), base64.StdEncoding.EncodeToString(encAccountBytes(t, bettor))},
			Value:                  base64.StdEncoding.EncodeToString(encI128Bytes(500000000)),
			TxHash:                 "tx-clm-42",
			InSuccessfulContractFn: &okFlag,
		},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req rpcRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("bad rpc request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "getLatestLedger":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  map[string]interface{}{"sequence": 1005},
			})
		case "getEvents":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result": map[string]interface{}{
					"latestLedger": 1005,
					"events":       events,
				},
			})
		default:
			t.Fatalf("unexpected RPC method: %s", req.Method)
		}
	}))
	defer srv.Close()

	memStore := store.NewMemoryStore()
	idx := NewSorobanIndexer(Config{
		RPCURL:       srv.URL,
		ContractID:   "CTEST",
		StartLedger:  1000,
		PollInterval: time.Second,
	}, memStore)

	if err := idx.SyncOnce(context.Background()); err != nil {
		t.Fatalf("SyncOnce failed: %v", err)
	}

	mkt, err := memStore.GetMarket(42)
	if err != nil {
		t.Fatalf("expected indexed market 42: %v", err)
	}
	if mkt.Title != "Will Soroban ship escrow?" {
		t.Errorf("unexpected title: %s", mkt.Title)
	}
	if mkt.TotalYesAmount != 500000000 {
		t.Errorf("expected total yes 500000000, got %d", mkt.TotalYesAmount)
	}
	if mkt.Outcome != models.OutcomeYes {
		t.Errorf("expected YES outcome, got %s", mkt.Outcome)
	}

	bets, err := memStore.GetUserBets(bettor)
	if err != nil || len(bets) != 1 || !bets[0].Claimed {
		t.Fatalf("expected 1 claimed bet for bettor, got %+v (err=%v)", bets, err)
	}

	status := idx.Status()
	if !status.Enabled || status.LastLedger != 1005 || status.EventsIndexed != 4 {
		t.Errorf("unexpected indexer status: %+v", status)
	}

	// Replaying events should be completely idempotent (pool does not double count)
	_ = memStore.SetIndexerCursor(999)
	if err := idx.SyncOnce(context.Background()); err != nil {
		t.Fatalf("second SyncOnce failed: %v", err)
	}
	mktAfter, _ := memStore.GetMarket(42)
	if mktAfter.TotalYesAmount != 500000000 {
		t.Errorf("pool double-counted on replay: got %d", mktAfter.TotalYesAmount)
	}
}
