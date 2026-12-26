package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/polaiLabs/polai-backend/internal/models"
	"github.com/polaiLabs/polai-backend/internal/stellar"
	"github.com/polaiLabs/polai-backend/internal/store"
)

type IndexerStatusProvider interface {
	Status() models.IndexerStatus
}

type APIHandler struct {
	store         store.Store
	adminAddress  string
	indexer       IndexerStatusProvider
	stellarClient *stellar.Client
	verifyOnChain bool
}

func NewAPIHandler(s store.Store) *APIHandler {
	return &APIHandler{
		store:         s,
		adminAddress:  strings.TrimSpace(os.Getenv("ADMIN_ADDRESS")),
		verifyOnChain: strings.EqualFold(strings.TrimSpace(os.Getenv("VERIFY_ONCHAIN_TX")), "true"),
	}
}

func (h *APIHandler) WithAdminAddress(addr string) *APIHandler {
	h.adminAddress = strings.TrimSpace(addr)
	return h
}

func (h *APIHandler) WithIndexer(provider IndexerStatusProvider) *APIHandler {
	h.indexer = provider
	return h
}

func (h *APIHandler) WithStellarClient(client *stellar.Client) *APIHandler {
	h.stellarClient = client
	return h
}

func (h *APIHandler) WithOnChainVerification(enabled bool) *APIHandler {
	h.verifyOnChain = enabled
	return h
}

func writeJSON(w http.ResponseWriter, status int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func (h *APIHandler) Health(dbDriver string, contractID string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]interface{}{
			"status":      "ok",
			"service":     "polai-backend",
			"network":     "STELLAR",
			"db_driver":   dbDriver,
			"contract_id": contractID,
		}
		if h.indexer != nil {
			resp["indexer"] = h.indexer.Status()
		} else {
			resp["indexer"] = models.IndexerStatus{Enabled: false, ContractID: contractID}
		}
		writeJSON(w, http.StatusOK, resp)
	}
}

// StellarNetwork exposes live Soroban RPC health, Stellar ledger height, protocol version, and indexer sync info.
func (h *APIHandler) StellarNetwork(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var netInfo stellar.NetworkInfo
	if h.stellarClient != nil {
		netInfo = h.stellarClient.GetNetworkInfo(r.Context())
	} else {
		netInfo = stellar.NetworkInfo{
			Network:           "TESTNET",
			NetworkPassphrase: stellar.TestnetPassphrase,
			RPCStatus:         "unconfigured",
		}
	}

	resp := map[string]interface{}{
		"stellar": netInfo,
	}
	if h.indexer != nil {
		resp["indexer"] = h.indexer.Status()
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"data": resp,
	})
}

func (h *APIHandler) ListMarkets(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	category := r.URL.Query().Get("category")
	markets, err := h.store.ListMarkets(category)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"data": markets,
	})
}

// HandleMarketSubroutes dispatches /api/markets/{id}, /api/markets/{id}/resolve, and /api/markets/{id}/claim
func (h *APIHandler) HandleMarketSubroutes(w http.ResponseWriter, r *http.Request) {
	trimmed := strings.TrimPrefix(r.URL.Path, "/api/markets/")
	trimmed = strings.Trim(trimmed, "/")
	parts := strings.Split(trimmed, "/")

	if len(parts) == 0 || parts[0] == "" {
		writeError(w, http.StatusBadRequest, "missing market id")
		return
	}

	id, err := strconv.ParseUint(parts[0], 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid market id")
		return
	}

	if len(parts) == 1 {
		h.getMarketByID(w, r, id)
		return
	}

	if len(parts) == 2 {
		switch parts[1] {
		case "resolve":
			h.resolveMarketByID(w, r, id)
			return
		case "claim":
			h.claimMarketByID(w, r, id)
			return
		}
	}

	writeError(w, http.StatusNotFound, "endpoint not found")
}

func (h *APIHandler) GetMarket(w http.ResponseWriter, r *http.Request) {
	h.HandleMarketSubroutes(w, r)
}

func (h *APIHandler) getMarketByID(w http.ResponseWriter, r *http.Request, id uint64) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	m, err := h.store.GetMarket(id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "market not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"data": m,
	})
}

func (h *APIHandler) CreateMarket(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req models.CreateMarketRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	req.Title = strings.TrimSpace(req.Title)
	req.Creator = strings.TrimSpace(req.Creator)
	req.Resolver = strings.TrimSpace(req.Resolver)

	if req.Title == "" {
		writeError(w, http.StatusBadRequest, "title is required")
		return
	}
	if err := stellar.ValidateAddress(req.Creator); err != nil {
		writeError(w, http.StatusBadRequest, "creator: "+err.Error())
		return
	}
	if req.Resolver == "" {
		req.Resolver = req.Creator
	} else if err := stellar.ValidateAddress(req.Resolver); err != nil {
		writeError(w, http.StatusBadRequest, "resolver: "+err.Error())
		return
	}
	if req.Deadline <= 0 {
		writeError(w, http.StatusBadRequest, "valid deadline unix timestamp is required")
		return
	}

	m, err := h.store.CreateMarket(req)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusCreated, map[string]interface{}{
		"data": m,
	})
}

func (h *APIHandler) resolveMarketByID(w http.ResponseWriter, r *http.Request, id uint64) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req models.ResolveMarketRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	req.Caller = strings.TrimSpace(req.Caller)
	if err := stellar.ValidateAddress(req.Caller); err != nil {
		writeError(w, http.StatusBadRequest, "caller: "+err.Error())
		return
	}

	existing, err := h.store.GetMarket(id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "market not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if req.Caller != existing.Resolver && (h.adminAddress == "" || req.Caller != h.adminAddress) {
		writeError(w, http.StatusForbidden, "caller is not authorized to resolve this market")
		return
	}

	resolved, err := h.store.ResolveMarket(id, req.Outcome)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrInvalidOutcome):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, store.ErrAlreadyResolved):
			writeError(w, http.StatusConflict, err.Error())
		case errors.Is(err, store.ErrNotFound):
			writeError(w, http.StatusNotFound, "market not found")
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"data": resolved,
	})
}

func (h *APIHandler) claimMarketByID(w http.ResponseWriter, r *http.Request, id uint64) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req models.ClaimPositionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	req.MarketID = id
	h.executeClaim(w, req)
}

func (h *APIHandler) ClaimPosition(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req models.ClaimPositionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	h.executeClaim(w, req)
}

func (h *APIHandler) executeClaim(w http.ResponseWriter, req models.ClaimPositionRequest) {
	req.User = strings.TrimSpace(req.User)
	if req.MarketID == 0 {
		writeError(w, http.StatusBadRequest, "market_id is required")
		return
	}
	if err := stellar.ValidateAddress(req.User); err != nil {
		writeError(w, http.StatusBadRequest, "user: "+err.Error())
		return
	}

	updated, err := h.store.MarkPositionClaimed(req.MarketID, req.User)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeError(w, http.StatusNotFound, "market not found")
		case errors.Is(err, store.ErrNotResolved):
			writeError(w, http.StatusConflict, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"data": map[string]interface{}{
			"market_id":      req.MarketID,
			"user":           req.User,
			"claimed_bets":   updated,
			"claim_tx_hash":  req.TxHash,
			"already_synced": updated == 0,
		},
	})
}

func (h *APIHandler) RecordBet(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req models.PlaceBetRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	req.User = strings.TrimSpace(req.User)
	req.TxHash = strings.TrimSpace(req.TxHash)
	if req.MarketID == 0 {
		writeError(w, http.StatusBadRequest, "market_id is required")
		return
	}
	if err := stellar.ValidateAddress(req.User); err != nil {
		writeError(w, http.StatusBadRequest, "user: "+err.Error())
		return
	}
	if err := stellar.ValidateTxHash(req.TxHash); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if h.verifyOnChain && h.stellarClient != nil {
		if err := h.stellarClient.VerifyTransactionSuccess(r.Context(), req.TxHash); err != nil {
			writeError(w, http.StatusBadRequest, "on-chain verification failed: "+err.Error())
			return
		}
	}

	bet, err := h.store.RecordBet(req)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, store.ErrDuplicateBet):
			writeError(w, http.StatusConflict, err.Error())
		default:
			writeError(w, http.StatusBadRequest, err.Error())
		}
		return
	}

	writeJSON(w, http.StatusCreated, map[string]interface{}{
		"data": bet,
	})
}

func (h *APIHandler) GetUserPositions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	user := strings.TrimSpace(r.URL.Query().Get("user"))
	if err := stellar.ValidateAddress(user); err != nil {
		writeError(w, http.StatusBadRequest, "user: "+err.Error())
		return
	}

	bets, err := h.store.GetUserBets(user)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"data": bets,
	})
}

func WithCORS(next http.Handler) http.Handler {
	allowedOriginsEnv := os.Getenv("ALLOWED_ORIGINS")
	if allowedOriginsEnv == "" {
		allowedOriginsEnv = "*"
	}
	allowedList := strings.Split(allowedOriginsEnv, ",")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		allowOrigin := "*"

		if allowedOriginsEnv != "*" && origin != "" {
			for _, allowed := range allowedList {
				trimmed := strings.TrimSpace(allowed)
				if trimmed == origin ||
					"https://"+trimmed == origin ||
					"http://"+trimmed == origin ||
					trimmed == "*" {
					allowOrigin = origin
					break
				}
			}
		} else if allowedOriginsEnv != "*" {
			allowOrigin = strings.TrimSpace(allowedList[0])
		}

		w.Header().Set("Access-Control-Allow-Origin", allowOrigin)
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS, PUT, DELETE")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		w.Header().Set("Access-Control-Allow-Credentials", "true")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}
		next.ServeHTTP(w, r)
	})
}
