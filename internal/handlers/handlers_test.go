package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/polaiLabs/polai-backend/internal/models"
	"github.com/polaiLabs/polai-backend/internal/store"
)

func TestAPIHandlers_FullLifecycleAndStellarValidation(t *testing.T) {
	const (
		adminAddr    = "GCBC42NQP56ZHPWYFR3GRET2B4ATHMK3UJPVP7ETVHJ73XFJVNEB24PM"
		creatorAddr  = "GA5ZSEJYB37JRC5AVCIA5MOP4RHTM335X2KGX3IHOJAPP5RE34K4KZVN"
		resolverAddr = "GCBC42NQP56ZHPWYFR3GRET2B4ATHMK3UJPVP7ETVHJ73XFJVNEB24PM"
		userAddr     = "GA5ZSEJYB37JRC5AVCIA5MOP4RHTM335X2KGX3IHOJAPP5RE34K4KZVN"
		validTxHash  = "fb0f261ef1b2c6f680f154cafa653fe6890b6b0d74f9569ff6a6cd6e6f4cafe3"
	)

	s := store.NewMemoryStore()
	h := NewAPIHandler(s).WithAdminAddress(adminAddr)

	mux := http.NewServeMux()
	mux.HandleFunc("/health", h.Health("memory", "CDLZFC3SYJYDZT7K67VZ75HPJVIEUVNIXF47ZG2FB2RMQQVU2HHGCYSC"))
	mux.HandleFunc("/api/stellar/network", h.StellarNetwork)
	mux.HandleFunc("/api/markets", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			h.CreateMarket(w, r)
		} else {
			h.ListMarkets(w, r)
		}
	})
	mux.HandleFunc("/api/markets/", h.HandleMarketSubroutes)
	mux.HandleFunc("/api/bets", h.RecordBet)
	mux.HandleFunc("/api/positions", h.GetUserPositions)
	mux.HandleFunc("/api/positions/claim", h.ClaimPosition)

	// 1. Health & Stellar network endpoint
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 health, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/stellar/network", nil)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 stellar network, got %d", rec.Code)
	}

	// 2. Reject invalid non-Stellar address on CreateMarket
	badMarket, _ := json.Marshal(models.CreateMarketRequest{
		Creator:  "0xNotStellar",
		Resolver: resolverAddr,
		Title:    "Invalid creator test",
		Deadline: time.Now().Add(24 * time.Hour).Unix(),
	})
	req = httptest.NewRequest(http.MethodPost, "/api/markets", bytes.NewReader(badMarket))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-Stellar creator address, got %d", rec.Code)
	}

	// 3. Create valid Stellar market
	createBody, _ := json.Marshal(models.CreateMarketRequest{
		ID:          10,
		Creator:     creatorAddr,
		Resolver:    resolverAddr,
		Title:       "Will Stellar Protocol 26 activate before year-end?",
		Description: "Stellar validator quorum upgrade",
		Category:    "Protocol",
		Deadline:    time.Now().Add(48 * time.Hour).Unix(),
	})
	req = httptest.NewRequest(http.MethodPost, "/api/markets", bytes.NewReader(createBody))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 create market, got %d: %s", rec.Code, rec.Body.String())
	}

	// 4. Reject invalid tx hash format
	badBetBody, _ := json.Marshal(models.PlaceBetRequest{
		MarketID: 10,
		User:     userAddr,
		Outcome:  models.OutcomeYes,
		Amount:   250000000,
		TxHash:   "not-a-64-char-hex-hash",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/bets", bytes.NewReader(badBetBody))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid Stellar tx hash, got %d", rec.Code)
	}

	// 5. Record valid Stellar bet
	betBody, _ := json.Marshal(models.PlaceBetRequest{
		MarketID: 10,
		User:     userAddr,
		Outcome:  models.OutcomeYes,
		Amount:   250000000,
		TxHash:   validTxHash,
	})
	req = httptest.NewRequest(http.MethodPost, "/api/bets", bytes.NewReader(betBody))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 record bet, got %d: %s", rec.Code, rec.Body.String())
	}

	// 6. Unauthorized Stellar resolver gets 403
	unauthResolve, _ := json.Marshal(models.ResolveMarketRequest{
		Caller:  creatorAddr,
		Outcome: models.OutcomeYes,
	})
	req = httptest.NewRequest(http.MethodPost, "/api/markets/10/resolve", bytes.NewReader(unauthResolve))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for unauthorized resolver, got %d", rec.Code)
	}

	// 7. Authorized resolver succeeds
	resolveBody, _ := json.Marshal(models.ResolveMarketRequest{
		Caller:  resolverAddr,
		Outcome: models.OutcomeYes,
		TxHash:  validTxHash,
	})
	req = httptest.NewRequest(http.MethodPost, "/api/markets/10/resolve", bytes.NewReader(resolveBody))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 resolve market, got %d: %s", rec.Code, rec.Body.String())
	}

	// 8. Claim position succeeds
	claimBody, _ := json.Marshal(models.ClaimPositionRequest{
		User:   userAddr,
		TxHash: validTxHash,
	})
	req = httptest.NewRequest(http.MethodPost, "/api/markets/10/claim", bytes.NewReader(claimBody))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 claim position, got %d: %s", rec.Code, rec.Body.String())
	}

	// 9. Verify positions endpoint rejects invalid user address and returns claimed bet for valid address
	req = httptest.NewRequest(http.MethodGet, "/api/positions?user=bad-address", nil)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid user address, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/positions?user="+userAddr, nil)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 positions, got %d", rec.Code)
	}
	var posResp struct {
		Data []models.Bet `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &posResp); err != nil {
		t.Fatalf("failed to decode positions response: %v", err)
	}
	if len(posResp.Data) != 1 || !posResp.Data[0].Claimed {
		t.Fatalf("expected 1 claimed bet, got %+v", posResp.Data)
	}
}
