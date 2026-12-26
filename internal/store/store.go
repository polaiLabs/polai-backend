package store

import (
	"errors"

	"github.com/polaiLabs/polai-backend/internal/models"
)

var (
	ErrNotFound        = errors.New("record not found")
	ErrAlreadyClosed   = errors.New("market has already closed")
	ErrAlreadyResolved = errors.New("market has already been resolved")
	ErrNotResolved     = errors.New("market has not been resolved yet")
	ErrInvalidOutcome  = errors.New("invalid outcome")
	ErrInvalidAmount   = errors.New("amount must be greater than zero")
	ErrDuplicateBet    = errors.New("bet transaction already recorded")
	ErrUnauthorized    = errors.New("unauthorized caller")
)

type Store interface {
	ListMarkets(category string) ([]*models.Market, error)
	GetMarket(id uint64) (*models.Market, error)
	CreateMarket(req models.CreateMarketRequest) (*models.Market, error)
	UpsertMarketFromChain(m *models.Market) error
	ResolveMarket(id uint64, outcome models.Outcome) (*models.Market, error)
	RecordBet(req models.PlaceBetRequest) (*models.Bet, error)
	MarkPositionClaimed(marketID uint64, user string) (int64, error)
	GetUserBets(user string) ([]*models.Bet, error)
	GetIndexerCursor() (uint64, error)
	SetIndexerCursor(ledger uint64) error
}
