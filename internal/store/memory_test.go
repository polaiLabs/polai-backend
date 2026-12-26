package store

import (
	"errors"
	"testing"
	"time"

	"github.com/polaiLabs/polai-backend/internal/models"
)

func TestMemoryStore_Lifecycle(t *testing.T) {
	s := NewMemoryStore()

	// Initial Stellar ecosystem seeds
	markets, err := s.ListMarkets("")
	if err != nil {
		t.Fatalf("failed to list markets: %v", err)
	}
	if len(markets) != 4 {
		t.Fatalf("expected 4 Stellar seed markets, got %d", len(markets))
	}

	const creator = "GCBC42NQP56ZHPWYFR3GRET2B4ATHMK3UJPVP7ETVHJ73XFJVNEB24PM"
	const user1 = "GA5ZSEJYB37JRC5AVCIA5MOP4RHTM335X2KGX3IHOJAPP5RE34K4KZVN"
	const tx1 = "1111111111111111111111111111111111111111111111111111111111111111"
	const tx2 = "2222222222222222222222222222222222222222222222222222222222222222"

	// Create new Stellar market
	newMkt, err := s.CreateMarket(models.CreateMarketRequest{
		Creator:     creator,
		Resolver:    creator,
		Title:       "Will Soroban DeFi TVL cross $500M?",
		Description: "Stellar Soroban ecosystem TVL metric",
		Category:    "Soroban DeFi",
		Deadline:    time.Now().Add(24 * time.Hour).Unix(),
	})
	if err != nil {
		t.Fatalf("failed to create market: %v", err)
	}

	if newMkt.ID != 5 {
		t.Errorf("expected new market ID 5, got %d", newMkt.ID)
	}

	// Place Bet
	bet, err := s.RecordBet(models.PlaceBetRequest{
		MarketID: 5,
		User:     user1,
		Outcome:  models.OutcomeYes,
		Amount:   50000000,
		TxHash:   tx1,
	})
	if err != nil {
		t.Fatalf("failed to record bet: %v", err)
	}
	if bet.Amount != 50000000 {
		t.Errorf("expected bet amount 50000000, got %d", bet.Amount)
	}

	// Duplicate tx_hash rejected idempotently
	_, err = s.RecordBet(models.PlaceBetRequest{
		MarketID: 5,
		User:     user1,
		Outcome:  models.OutcomeYes,
		Amount:   50000000,
		TxHash:   tx1,
	})
	if !errors.Is(err, ErrDuplicateBet) {
		t.Errorf("expected ErrDuplicateBet, got %v", err)
	}

	// Claiming before resolution fails
	if _, err := s.MarkPositionClaimed(5, user1); !errors.Is(err, ErrNotResolved) {
		t.Errorf("expected ErrNotResolved before resolution, got %v", err)
	}

	// Resolve market
	resolved, err := s.ResolveMarket(5, models.OutcomeYes)
	if err != nil {
		t.Fatalf("failed to resolve market: %v", err)
	}
	if resolved.Outcome != models.OutcomeYes || resolved.ResolvedAt == nil {
		t.Errorf("expected resolved YES market with timestamp, got %+v", resolved)
	}

	// Resolving again fails
	if _, err := s.ResolveMarket(5, models.OutcomeNo); !errors.Is(err, ErrAlreadyResolved) {
		t.Errorf("expected ErrAlreadyResolved, got %v", err)
	}

	// Betting on resolved market fails
	if _, err := s.RecordBet(models.PlaceBetRequest{
		MarketID: 5,
		User:     creator,
		Outcome:  models.OutcomeNo,
		Amount:   100,
		TxHash:   tx2,
	}); !errors.Is(err, ErrAlreadyClosed) {
		t.Errorf("expected ErrAlreadyClosed after resolution, got %v", err)
	}

	// Claim position
	claimedCount, err := s.MarkPositionClaimed(5, user1)
	if err != nil {
		t.Fatalf("failed to mark claimed: %v", err)
	}
	if claimedCount != 1 {
		t.Errorf("expected 1 claimed bet, got %d", claimedCount)
	}

	// Check user positions
	userBets, err := s.GetUserBets(user1)
	if err != nil {
		t.Fatalf("failed to get user bets: %v", err)
	}
	if len(userBets) != 1 || !userBets[0].Claimed {
		t.Errorf("expected 1 claimed bet for user, got %+v", userBets)
	}

	// Indexer cursor persistence
	if err := s.SetIndexerCursor(987654); err != nil {
		t.Fatalf("failed to set cursor: %v", err)
	}
	cursor, err := s.GetIndexerCursor()
	if err != nil || cursor != 987654 {
		t.Errorf("expected cursor 987654, got %d (err=%v)", cursor, err)
	}
}
