package indexer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/polaiLabs/polai-backend/internal/models"
	"github.com/polaiLabs/polai-backend/internal/store"
)

type Config struct {
	RPCURL       string
	ContractID   string
	PollInterval time.Duration
	StartLedger  uint64
	HTTPClient   *http.Client
}

type SorobanIndexer struct {
	cfg    Config
	store  store.Store
	client *http.Client

	mu            sync.RWMutex
	lastLedger    uint64
	eventsIndexed uint64
	lastSyncAt    *time.Time
	lastError     string
}

func NewSorobanIndexer(cfg Config, s store.Store) *SorobanIndexer {
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 5 * time.Second
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	return &SorobanIndexer{
		cfg:    cfg,
		store:  s,
		client: httpClient,
	}
}

func (idx *SorobanIndexer) Status() models.IndexerStatus {
	idx.mu.RLock()
	defer idx.mu.RUnlock()

	var lastSync *time.Time
	if idx.lastSyncAt != nil {
		t := *idx.lastSyncAt
		lastSync = &t
	}
	return models.IndexerStatus{
		Enabled:       idx.cfg.RPCURL != "" && idx.cfg.ContractID != "",
		ContractID:    idx.cfg.ContractID,
		LastLedger:    idx.lastLedger,
		EventsIndexed: idx.eventsIndexed,
		LastSyncAt:    lastSync,
		LastError:     idx.lastError,
	}
}

// Start runs the Soroban RPC polling loop until ctx is cancelled.
func (idx *SorobanIndexer) Start(ctx context.Context) {
	if idx.cfg.RPCURL == "" || idx.cfg.ContractID == "" {
		return
	}

	log.Printf("Starting Soroban event indexer for contract %s via %s (poll every %s)",
		idx.cfg.ContractID, idx.cfg.RPCURL, idx.cfg.PollInterval)

	// Run an initial sync right away
	if err := idx.SyncOnce(ctx); err != nil {
		log.Printf("Soroban indexer initial sync warning: %v", err)
	}

	ticker := time.NewTicker(idx.cfg.PollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			log.Println("Soroban event indexer stopped.")
			return
		case <-ticker.C:
			if err := idx.SyncOnce(ctx); err != nil && !errors.Is(err, context.Canceled) {
				log.Printf("Soroban indexer sync error: %v", err)
			}
		}
	}
}

type rpcRequest struct {
	JSONRPC string      `json:"jsonrpc"`
	ID      int         `json:"id"`
	Method  string      `json:"method"`
	Params  interface{} `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type latestLedgerResponse struct {
	Result *struct {
		Sequence uint64 `json:"sequence"`
	} `json:"result"`
	Error *rpcError `json:"error"`
}

type getEventsParams struct {
	StartLedger uint64           `json:"startLedger"`
	Filters     []getEventFilter `json:"filters"`
	Pagination  *eventPagination `json:"pagination,omitempty"`
}

type getEventFilter struct {
	Type        string   `json:"type"`
	ContractIDs []string `json:"contractIds"`
}

type eventPagination struct {
	Limit uint32 `json:"limit"`
}

type rpcEvent struct {
	ID                     string   `json:"id"`
	Ledger                 uint64   `json:"ledger"`
	ContractID             string   `json:"contractId"`
	Topic                  []string `json:"topic"`
	Value                  string   `json:"value"`
	TxHash                 string   `json:"txHash"`
	InSuccessfulContractFn *bool    `json:"inSuccessfulContractCall,omitempty"`
}

type getEventsResponse struct {
	Result *struct {
		Events       []rpcEvent `json:"events"`
		LatestLedger uint64     `json:"latestLedger"`
	} `json:"result"`
	Error *rpcError `json:"error"`
}

// SyncOnce fetches any new contract events since the persisted ledger cursor and applies them to the store.
func (idx *SorobanIndexer) SyncOnce(ctx context.Context) error {
	cursor, err := idx.store.GetIndexerCursor()
	if err != nil {
		idx.recordError(err)
		return err
	}

	latest, err := idx.fetchLatestLedger(ctx)
	if err != nil {
		idx.recordError(err)
		return err
	}

	startLedger := cursor
	if startLedger == 0 {
		if idx.cfg.StartLedger > 0 {
			startLedger = idx.cfg.StartLedger
		} else {
			// Look back slightly on cold boot (~500 ledgers / ~40 min) without exceeding retention
			if latest > 500 {
				startLedger = latest - 500
			} else if latest > 0 {
				startLedger = 1
			}
		}
	} else {
		if latest <= cursor {
			// No new Stellar ledger has closed since last sync
			now := time.Now().UTC()
			idx.mu.Lock()
			idx.lastLedger = latest
			idx.lastSyncAt = &now
			idx.lastError = ""
			idx.mu.Unlock()
			return nil
		}
		startLedger = cursor + 1
	}

	events, latestLedger, err := idx.fetchEvents(ctx, startLedger)
	if err != nil {
		// If stored cursor fell behind RPC ledger retention window, resync from latest ledger
		if latest, lErr := idx.fetchLatestLedger(ctx); lErr == nil && latest > 0 && startLedger < latest {
			_ = idx.store.SetIndexerCursor(latest)
			idx.mu.Lock()
			idx.lastLedger = latest
			idx.lastError = err.Error()
			idx.mu.Unlock()
		} else {
			idx.recordError(err)
		}
		return err
	}

	var processed uint64
	for _, ev := range events {
		if ev.InSuccessfulContractFn != nil && !*ev.InSuccessfulContractFn {
			continue
		}
		if err := idx.applyEvent(ev); err != nil {
			log.Printf("Soroban indexer skipped event %s (tx=%s): %v", ev.ID, ev.TxHash, err)
			continue
		}
		processed++
	}

	nextCursor := latestLedger
	if nextCursor == 0 && len(events) > 0 {
		nextCursor = events[len(events)-1].Ledger
	}
	if nextCursor > cursor {
		if err := idx.store.SetIndexerCursor(nextCursor); err != nil {
			idx.recordError(err)
			return err
		}
	}

	now := time.Now().UTC()
	idx.mu.Lock()
	if nextCursor > 0 {
		idx.lastLedger = nextCursor
	}
	idx.eventsIndexed += processed
	idx.lastSyncAt = &now
	idx.lastError = ""
	idx.mu.Unlock()

	return nil
}

func (idx *SorobanIndexer) recordError(err error) {
	idx.mu.Lock()
	idx.lastError = err.Error()
	idx.mu.Unlock()
}

func (idx *SorobanIndexer) fetchLatestLedger(ctx context.Context) (uint64, error) {
	var resp latestLedgerResponse
	if err := idx.rpcCall(ctx, "getLatestLedger", nil, &resp); err != nil {
		return 0, err
	}
	if resp.Error != nil {
		return 0, fmt.Errorf("rpc getLatestLedger error %d: %s", resp.Error.Code, resp.Error.Message)
	}
	if resp.Result == nil {
		return 0, errors.New("rpc getLatestLedger returned empty result")
	}
	return resp.Result.Sequence, nil
}

func (idx *SorobanIndexer) fetchEvents(ctx context.Context, startLedger uint64) ([]rpcEvent, uint64, error) {
	params := getEventsParams{
		StartLedger: startLedger,
		Filters: []getEventFilter{
			{
				Type:        "contract",
				ContractIDs: []string{idx.cfg.ContractID},
			},
		},
		Pagination: &eventPagination{Limit: 100},
	}

	var resp getEventsResponse
	if err := idx.rpcCall(ctx, "getEvents", params, &resp); err != nil {
		return nil, 0, err
	}
	if resp.Error != nil {
		return nil, 0, fmt.Errorf("rpc getEvents error %d: %s", resp.Error.Code, resp.Error.Message)
	}
	if resp.Result == nil {
		return nil, 0, nil
	}
	return resp.Result.Events, resp.Result.LatestLedger, nil
}

func (idx *SorobanIndexer) rpcCall(ctx context.Context, method string, params interface{}, out interface{}) error {
	bodyBytes, err := json.Marshal(rpcRequest{
		JSONRPC: "2.0",
		ID:      1,
		Method:  method,
		Params:  params,
	})
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, idx.cfg.RPCURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	res, err := idx.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()

	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("rpc http status %d", res.StatusCode)
	}

	return json.NewDecoder(res.Body).Decode(out)
}

func (idx *SorobanIndexer) applyEvent(ev rpcEvent) error {
	if len(ev.Topic) < 2 {
		return errors.New("event has fewer than 2 topics")
	}

	nameVal, err := DecodeScValBase64(ev.Topic[0])
	if err != nil {
		return fmt.Errorf("decode event name: %w", err)
	}
	marketIDVal, err := DecodeScValBase64(ev.Topic[1])
	if err != nil {
		return fmt.Errorf("decode market id: %w", err)
	}
	marketID := marketIDVal.U64

	dataVal, err := DecodeScValBase64(ev.Value)
	if err != nil {
		return fmt.Errorf("decode event value: %w", err)
	}

	switch nameVal.Str {
	case "mkt_new":
		return idx.handleMarketCreated(marketID, dataVal)
	case "bet_new":
		if len(ev.Topic) < 3 {
			return errors.New("bet_new missing user topic")
		}
		userVal, err := DecodeScValBase64(ev.Topic[2])
		if err != nil {
			return fmt.Errorf("decode bet user: %w", err)
		}
		return idx.handleBetPlaced(marketID, userVal.Address, ev.TxHash, ev.ID, dataVal)
	case "mkt_res":
		return idx.handleMarketResolved(marketID, dataVal)
	case "mkt_clm":
		if len(ev.Topic) < 3 {
			return errors.New("mkt_clm missing user topic")
		}
		userVal, err := DecodeScValBase64(ev.Topic[2])
		if err != nil {
			return fmt.Errorf("decode claim user: %w", err)
		}
		return idx.handleWinningsClaimed(marketID, userVal.Address)
	default:
		return nil
	}
}

func (idx *SorobanIndexer) handleMarketCreated(marketID uint64, val ScVal) error {
	m := &models.Market{
		ID:       marketID,
		Category: "Ecosystem",
		Outcome:  models.OutcomePending,
	}

	if val.Type == scvVec && len(val.Vec) >= 5 {
		m.Creator = val.Vec[0].Address
		m.Resolver = val.Vec[1].Address
		m.Title = val.Vec[2].Str
		m.Description = val.Vec[3].Str
		m.Deadline = time.Unix(int64(val.Vec[4].U64), 0).UTC()
	} else if val.Type == scvU64 {
		// Backward compatibility with legacy mkt_new event carrying only deadline
		m.Title = fmt.Sprintf("On-Chain Market #%d", marketID)
		m.Deadline = time.Unix(int64(val.U64), 0).UTC()
	} else {
		return fmt.Errorf("unexpected mkt_new value type %d", val.Type)
	}

	return idx.store.UpsertMarketFromChain(m)
}

func (idx *SorobanIndexer) handleBetPlaced(marketID uint64, user string, txHash string, eventID string, val ScVal) error {
	if val.Type != scvVec || len(val.Vec) < 2 {
		return errors.New("bet_new value must be 2-element tuple (outcome, amount)")
	}

	outcome, err := outcomeFromCode(val.Vec[0].U32)
	if err != nil {
		return err
	}
	amount, err := val.Vec[1].Int64Amount()
	if err != nil {
		return err
	}

	id := txHash
	if id == "" {
		id = eventID
	}

	_, err = idx.store.RecordBet(models.PlaceBetRequest{
		MarketID: marketID,
		User:     user,
		Outcome:  outcome,
		Amount:   amount,
		TxHash:   id,
	})
	if errors.Is(err, store.ErrDuplicateBet) {
		return nil
	}
	return err
}

func (idx *SorobanIndexer) handleMarketResolved(marketID uint64, val ScVal) error {
	outcome, err := outcomeFromCode(val.U32)
	if err != nil {
		return err
	}
	_, err = idx.store.ResolveMarket(marketID, outcome)
	if errors.Is(err, store.ErrAlreadyResolved) {
		return nil
	}
	return err
}

func (idx *SorobanIndexer) handleWinningsClaimed(marketID uint64, user string) error {
	_, err := idx.store.MarkPositionClaimed(marketID, user)
	return err
}

func outcomeFromCode(code uint32) (models.Outcome, error) {
	switch code {
	case 1:
		return models.OutcomeYes, nil
	case 2:
		return models.OutcomeNo, nil
	case 3:
		return models.OutcomeInvalid, nil
	default:
		return "", fmt.Errorf("unknown outcome code %d", code)
	}
}
