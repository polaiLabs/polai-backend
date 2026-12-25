package store

import (
	"sort"
	"sync"
	"time"

	"github.com/polai/backend/internal/models"
)

type MemoryStore struct {
	mu            sync.RWMutex
	markets       map[uint64]*models.Market
	bets          map[string][]*models.Bet
	betByID       map[string]*models.Bet
	nextID        uint64
	indexerCursor uint64
}

func NewMemoryStore() *MemoryStore {
	s := &MemoryStore{
		markets: make(map[uint64]*models.Market),
		bets:    make(map[string][]*models.Bet),
		betByID: make(map[string]*models.Bet),
		nextID:  1,
	}
	s.seedInitialMarkets()
	return s
}

func (s *MemoryStore) seedInitialMarkets() {
	now := time.Now()
	s.markets[1] = &models.Market{
		ID:             1,
		Creator:        "GCBC42NQP56ZHPWYFR3GRET2B4ATHMK3UJPVP7ETVHJ73XFJVNEB24PM",
		Resolver:       "GCBC42NQP56ZHPWYFR3GRET2B4ATHMK3UJPVP7ETVHJ73XFJVNEB24PM",
		Title:          "Will Stellar Soroban reach 50M total contract transactions in Q4?",
		Description:    "Resolves to YES if public ledger stats report 50,000,000+ contract invocations before Dec 31.",
		Category:       "Crypto",
		Deadline:       now.Add(14 * 24 * time.Hour),
		TotalYesAmount: 68000000000,
		TotalNoAmount:  32000000000,
		Outcome:        models.OutcomePending,
		CreatedAt:      now.Add(-2 * 24 * time.Hour),
	}
	s.markets[2] = &models.Market{
		ID:             2,
		Creator:        "GCBC42NQP56ZHPWYFR3GRET2B4ATHMK3UJPVP7ETVHJ73XFJVNEB24PM",
		Resolver:       "GCBC42NQP56ZHPWYFR3GRET2B4ATHMK3UJPVP7ETVHJ73XFJVNEB24PM",
		Title:          "Will OpenAI release GPT-5 before end of 2026?",
		Description:    "Resolves to YES upon public deployment of OpenAI model titled GPT-5.",
		Category:       "AI/Tech",
		Deadline:       now.Add(60 * 24 * time.Hour),
		TotalYesAmount: 42000000000,
		TotalNoAmount:  58000000000,
		Outcome:        models.OutcomePending,
		CreatedAt:      now.Add(-1 * 24 * time.Hour),
	}
	s.nextID = 3
}

func cloneMarket(m *models.Market) *models.Market {
	cp := *m
	if m.ResolvedAt != nil {
		t := *m.ResolvedAt
		cp.ResolvedAt = &t
	}
	return &cp
}

func (s *MemoryStore) ListMarkets(category string) ([]*models.Market, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	res := make([]*models.Market, 0, len(s.markets))
	for _, m := range s.markets {
		if category == "" || m.Category == category {
			res = append(res, cloneMarket(m))
		}
	}
	sort.Slice(res, func(i, j int) bool {
		return res[i].ID > res[j].ID
	})
	return res, nil
}

func (s *MemoryStore) GetMarket(id uint64) (*models.Market, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	m, ok := s.markets[id]
	if !ok {
		return nil, ErrNotFound
	}
	return cloneMarket(m), nil
}

func (s *MemoryStore) CreateMarket(req models.CreateMarketRequest) (*models.Market, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	id := req.ID
	if id == 0 {
		id = s.nextID
	}
	if id >= s.nextID {
		s.nextID = id + 1
	}

	category := req.Category
	if category == "" {
		category = "Crypto"
	}

	m := &models.Market{
		ID:             id,
		Creator:        req.Creator,
		Resolver:       req.Resolver,
		Title:          req.Title,
		Description:    req.Description,
		Category:       category,
		Deadline:       time.Unix(req.Deadline, 0).UTC(),
		TotalYesAmount: 0,
		TotalNoAmount:  0,
		Outcome:        models.OutcomePending,
		CreatedAt:      time.Now().UTC(),
	}
	s.markets[id] = m
	return cloneMarket(m), nil
}

func (s *MemoryStore) UpsertMarketFromChain(m *models.Market) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if existing, ok := s.markets[m.ID]; ok {
		if m.Title != "" {
			existing.Title = m.Title
		}
		if m.Description != "" {
			existing.Description = m.Description
		}
		if m.Creator != "" {
			existing.Creator = m.Creator
		}
		if m.Resolver != "" {
			existing.Resolver = m.Resolver
		}
		if !m.Deadline.IsZero() {
			existing.Deadline = m.Deadline
		}
		return nil
	}

	cp := cloneMarket(m)
	if cp.Category == "" {
		cp.Category = "Crypto"
	}
	if cp.Outcome == "" {
		cp.Outcome = models.OutcomePending
	}
	if cp.CreatedAt.IsZero() {
		cp.CreatedAt = time.Now().UTC()
	}
	s.markets[cp.ID] = cp
	if cp.ID >= s.nextID {
		s.nextID = cp.ID + 1
	}
	return nil
}

func (s *MemoryStore) ResolveMarket(id uint64, outcome models.Outcome) (*models.Market, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if outcome != models.OutcomeYes && outcome != models.OutcomeNo && outcome != models.OutcomeInvalid {
		return nil, ErrInvalidOutcome
	}

	m, ok := s.markets[id]
	if !ok {
		return nil, ErrNotFound
	}
	if m.Outcome != models.OutcomePending {
		return nil, ErrAlreadyResolved
	}

	now := time.Now().UTC()
	m.Outcome = outcome
	m.ResolvedAt = &now
	return cloneMarket(m), nil
}

func (s *MemoryStore) RecordBet(req models.PlaceBetRequest) (*models.Bet, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if req.Amount <= 0 {
		return nil, ErrInvalidAmount
	}
	if req.Outcome != models.OutcomeYes && req.Outcome != models.OutcomeNo {
		return nil, ErrInvalidOutcome
	}
	if req.TxHash != "" {
		if _, exists := s.betByID[req.TxHash]; exists {
			return nil, ErrDuplicateBet
		}
	}

	m, ok := s.markets[req.MarketID]
	if !ok {
		return nil, ErrNotFound
	}
	if time.Now().After(m.Deadline) || m.Outcome != models.OutcomePending {
		return nil, ErrAlreadyClosed
	}

	if req.Outcome == models.OutcomeYes {
		m.TotalYesAmount += req.Amount
	} else {
		m.TotalNoAmount += req.Amount
	}

	bet := &models.Bet{
		ID:        req.TxHash,
		MarketID:  req.MarketID,
		User:      req.User,
		Outcome:   req.Outcome,
		Amount:    req.Amount,
		TxHash:    req.TxHash,
		Claimed:   false,
		CreatedAt: time.Now().UTC(),
	}

	if req.TxHash != "" {
		s.betByID[req.TxHash] = bet
	}
	s.bets[req.User] = append(s.bets[req.User], bet)
	cp := *bet
	return &cp, nil
}

func (s *MemoryStore) MarkPositionClaimed(marketID uint64, user string) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	m, ok := s.markets[marketID]
	if !ok {
		return 0, ErrNotFound
	}
	if m.Outcome == models.OutcomePending {
		return 0, ErrNotResolved
	}

	var updated int64
	for _, b := range s.bets[user] {
		if b.MarketID == marketID && !b.Claimed {
			b.Claimed = true
			updated++
		}
	}
	return updated, nil
}

func (s *MemoryStore) GetUserBets(user string) ([]*models.Bet, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	userBets := s.bets[user]
	res := make([]*models.Bet, 0, len(userBets))
	for _, b := range userBets {
		cp := *b
		res = append(res, &cp)
	}
	return res, nil
}

func (s *MemoryStore) GetIndexerCursor() (uint64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.indexerCursor, nil
}

func (s *MemoryStore) SetIndexerCursor(ledger uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.indexerCursor = ledger
	return nil
}
