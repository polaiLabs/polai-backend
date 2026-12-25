package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/polai/backend/internal/models"
	"github.com/polai/backend/internal/store"
)

func TestAPIHandlers_FullLifecycle(t *testing.T) {
	s := store.NewMemoryStore()
	h := NewAPIHandler(s).WithAdminAddress("GADMIN")

	mux := http.NewServeMux()
	mux.HandleFunc("/health", h.Health("memory", "CTEST"))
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

	// 1. Health endpoint
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 health, got %d", rec.Code)
	}

	// 2. Create market
	createBody, _ := json.Marshal(models.CreateMarketRequest{
		ID:          10,
		Creator:     "GCREATOR",
		Resolver:    "GRESOLVER",
		Title:       "Will XLM break $1?",
		Description: "Price market",
		Category:    "Crypto",
		Deadline:    time.Now().Add(48 * time.Hour).Unix(),
	})
	req = httptest.NewRequest(http.MethodPost, "/api/markets", bytes.NewReader(createBody))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 create market, got %d: %s", rec.Code, rec.Body.String())
	}

	// 3. Record bet
	betBody, _ := json.Marshal(models.PlaceBetRequest{
		MarketID: 10,
		User:     "GUSER1",
		Outcome:  models.OutcomeYes,
		Amount:   250000000,
		TxHash:   "tx-hash-10-1",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/bets", bytes.NewReader(betBody))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 record bet, got %d: %s", rec.Code, rec.Body.String())
	}

	// 4. Unauthorized resolver gets 403
	unauthResolve, _ := json.Marshal(models.ResolveMarketRequest{
		Caller:  "GRANDO",
		Outcome: models.OutcomeYes,
	})
	req = httptest.NewRequest(http.MethodPost, "/api/markets/10/resolve", bytes.NewReader(unauthResolve))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for unauthorized resolver, got %d", rec.Code)
	}

	// 5. Authorized resolver succeeds
	resolveBody, _ := json.Marshal(models.ResolveMarketRequest{
		Caller:  "GRESOLVER",
		Outcome: models.OutcomeYes,
		TxHash:  "tx-resolve-10",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/markets/10/resolve", bytes.NewReader(resolveBody))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 resolve market, got %d: %s", rec.Code, rec.Body.String())
	}

	// 6. Claim position succeeds
	claimBody, _ := json.Marshal(models.ClaimPositionRequest{
		User:   "GUSER1",
		TxHash: "tx-claim-10",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/markets/10/claim", bytes.NewReader(claimBody))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 claim position, got %d: %s", rec.Code, rec.Body.String())
	}

	// 7. Verify positions endpoint shows claimed = true
	req = httptest.NewRequest(http.MethodGet, "/api/positions?user=GUSER1", nil)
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
