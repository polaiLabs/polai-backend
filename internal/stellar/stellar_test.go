package stellar

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestStrKeyValidation(t *testing.T) {
	validAccount := "GCBC42NQP56ZHPWYFR3GRET2B4ATHMK3UJPVP7ETVHJ73XFJVNEB24PM"
	validContract := "CDLZFC3SYJYDZT7K67VZ75HPJVIEUVNIXF47ZG2FB2RMQQVU2HHGCYSC"

	if err := ValidateAccountID(validAccount); err != nil {
		t.Fatalf("expected valid Stellar account, got %v", err)
	}
	if err := ValidateContractID(validContract); err != nil {
		t.Fatalf("expected valid Soroban contract, got %v", err)
	}
	if err := ValidateAddress(validAccount); err != nil {
		t.Fatalf("expected valid address for account, got %v", err)
	}
	if err := ValidateAddress(validContract); err != nil {
		t.Fatalf("expected valid address for contract, got %v", err)
	}

	// Bad checksum (last char flipped)
	badChecksum := "GCBC42NQP56ZHPWYFR3GRET2B4ATHMK3UJPVP7ETVHJ73XFJVNEB24PN"
	if err := ValidateAccountID(badChecksum); err == nil {
		t.Fatal("expected error for invalid StrKey checksum")
	}

	// Non-Stellar strings rejected
	for _, bad := range []string{"", "0x1234", "GCreator", "not-a-stellar-key"} {
		if err := ValidateAddress(bad); err == nil {
			t.Fatalf("expected error for invalid address %q", bad)
		}
	}

	// Stellar transaction hash validation
	validHash := "fb0f261ef1b2c6f680f154cafa653fe6890b6b0d74f9569ff6a6cd6e6f4cafe3"
	if err := ValidateTxHash(validHash); err != nil {
		t.Fatalf("expected valid tx hash, got %v", err)
	}
	for _, badHash := range []string{"", "0xabc123", "zz0f261ef1b2c6f680f154cafa653fe6890b6b0d74f9569ff6a6cd6e6f4cafe3"} {
		if err := ValidateTxHash(badHash); err == nil {
			t.Fatalf("expected error for invalid tx hash %q", badHash)
		}
	}
}

func TestRPCClient_NetworkInfoAndVerifyTx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req rpcReq
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "getHealth":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"jsonrpc": "2.0",
				"id":      1,
				"result":  map[string]interface{}{"status": "healthy", "latestLedger": 6442000},
			})
		case "getLatestLedger":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"jsonrpc": "2.0",
				"id":      1,
				"result":  map[string]interface{}{"sequence": 6442005, "protocolVersion": 25},
			})
		case "getVersionInfo":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"jsonrpc": "2.0",
				"id":      1,
				"result":  map[string]interface{}{"version": "25.0.0", "protocol_version": 25},
			})
		case "getTransaction":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"jsonrpc": "2.0",
				"id":      1,
				"result":  map[string]interface{}{"status": "SUCCESS"},
			})
		}
	}))
	defer srv.Close()

	client := NewClient(NetworkConfig{
		Network:           "TESTNET",
		SorobanRPCURL:     srv.URL,
		HorizonURL:        "https://horizon-testnet.stellar.org",
		ContractID:        "CCK3DKDEZLS3LN2ROMBWSMTQKZTB7WADUWFYRGH4HYONVRFPMBOYYSDO",
		CollateralTokenID: "CDLZFC3SYJYDZT7K67VZ75HPJVIEUVNIXF47ZG2FB2RMQQVU2HHGCYSC",
	})

	info := client.GetNetworkInfo(context.Background())
	if info.RPCStatus != "healthy" || info.LatestLedger != 6442005 || info.ProtocolVersion != 25 {
		t.Fatalf("unexpected network info: %+v", info)
	}

	validHash := "fb0f261ef1b2c6f680f154cafa653fe6890b6b0d74f9569ff6a6cd6e6f4cafe3"
	if err := client.VerifyTransactionSuccess(context.Background(), validHash); err != nil {
		t.Fatalf("expected verified tx success, got %v", err)
	}
}
