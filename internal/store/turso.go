package store

import (
	"database/sql"
	"fmt"
	"strconv"
	"time"

	"github.com/polaiLabs/polai-backend/internal/models"
	_ "github.com/tursodatabase/libsql-client-go/libsql"
)

type TursoStore struct {
	db *sql.DB
}

func NewTursoStore(databaseURL string, authToken string) (*TursoStore, error) {
	connStr := databaseURL
	if authToken != "" {
		connStr = fmt.Sprintf("%s?authToken=%s", databaseURL, authToken)
	}

	db, err := sql.Open("libsql", connStr)
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("failed to ping Turso database: %w", err)
	}

	s := &TursoStore{db: db}
	if err := s.autoMigrate(); err != nil {
		return nil, fmt.Errorf("failed to auto migrate schema: %w", err)
	}

	return s, nil
}

func (s *TursoStore) autoMigrate() error {
	schema := `
	CREATE TABLE IF NOT EXISTS markets (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		creator TEXT NOT NULL,
		resolver TEXT NOT NULL,
		title TEXT NOT NULL,
		description TEXT NOT NULL,
		category TEXT NOT NULL,
		deadline DATETIME NOT NULL,
		total_yes_amount INTEGER DEFAULT 0,
		total_no_amount INTEGER DEFAULT 0,
		outcome TEXT DEFAULT 'PENDING',
		resolved_at DATETIME,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS bets (
		id TEXT PRIMARY KEY,
		market_id INTEGER NOT NULL REFERENCES markets(id) ON DELETE CASCADE,
		user_address TEXT NOT NULL,
		outcome TEXT NOT NULL,
		amount INTEGER NOT NULL,
		tx_hash TEXT NOT NULL,
		claimed BOOLEAN DEFAULT 0,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS sync_state (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE INDEX IF NOT EXISTS idx_bets_user ON bets(user_address);
	CREATE INDEX IF NOT EXISTS idx_bets_market ON bets(market_id);
	`

	_, err := s.db.Exec(schema)
	return err
}

func (s *TursoStore) ListMarkets(category string) ([]*models.Market, error) {
	query := `SELECT id, creator, resolver, title, description, category, deadline, 
	          total_yes_amount, total_no_amount, outcome, resolved_at, created_at 
	          FROM markets`
	var rows *sql.Rows
	var err error

	if category != "" {
		query += " WHERE category = ? ORDER BY id DESC"
		rows, err = s.db.Query(query, category)
	} else {
		query += " ORDER BY id DESC"
		rows, err = s.db.Query(query)
	}

	if err != nil {
		return nil, err
	}
	defer rows.Close()

	markets := make([]*models.Market, 0)
	for rows.Next() {
		var m models.Market
		var deadlineStr, createdAtStr string
		var resolvedAtStr sql.NullString

		err := rows.Scan(
			&m.ID, &m.Creator, &m.Resolver, &m.Title, &m.Description, &m.Category,
			&deadlineStr, &m.TotalYesAmount, &m.TotalNoAmount, &m.Outcome,
			&resolvedAtStr, &createdAtStr,
		)
		if err != nil {
			return nil, err
		}

		m.Deadline, _ = time.Parse(time.RFC3339, deadlineStr)
		m.CreatedAt, _ = time.Parse(time.RFC3339, createdAtStr)
		if resolvedAtStr.Valid {
			t, _ := time.Parse(time.RFC3339, resolvedAtStr.String)
			m.ResolvedAt = &t
		}

		markets = append(markets, &m)
	}

	return markets, nil
}

func (s *TursoStore) GetMarket(id uint64) (*models.Market, error) {
	query := `SELECT id, creator, resolver, title, description, category, deadline, 
	          total_yes_amount, total_no_amount, outcome, resolved_at, created_at 
	          FROM markets WHERE id = ?`
	row := s.db.QueryRow(query, id)

	var m models.Market
	var deadlineStr, createdAtStr string
	var resolvedAtStr sql.NullString

	err := row.Scan(
		&m.ID, &m.Creator, &m.Resolver, &m.Title, &m.Description, &m.Category,
		&deadlineStr, &m.TotalYesAmount, &m.TotalNoAmount, &m.Outcome,
		&resolvedAtStr, &createdAtStr,
	)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	m.Deadline, _ = time.Parse(time.RFC3339, deadlineStr)
	m.CreatedAt, _ = time.Parse(time.RFC3339, createdAtStr)
	if resolvedAtStr.Valid {
		t, _ := time.Parse(time.RFC3339, resolvedAtStr.String)
		m.ResolvedAt = &t
	}

	return &m, nil
}

func (s *TursoStore) CreateMarket(req models.CreateMarketRequest) (*models.Market, error) {
	deadline := time.Unix(req.Deadline, 0).UTC()
	now := time.Now().UTC()
	category := req.Category
	if category == "" {
		category = "Ecosystem"
	}

	var id uint64
	if req.ID > 0 {
		query := `INSERT INTO markets (id, creator, resolver, title, description, category, deadline, total_yes_amount, total_no_amount, outcome, created_at)
		          VALUES (?, ?, ?, ?, ?, ?, ?, 0, 0, 'PENDING', ?)
		          ON CONFLICT(id) DO UPDATE SET
		            creator = excluded.creator,
		            resolver = excluded.resolver,
		            title = excluded.title,
		            description = excluded.description,
		            category = excluded.category,
		            deadline = excluded.deadline
		          RETURNING id`
		err := s.db.QueryRow(query, req.ID, req.Creator, req.Resolver, req.Title, req.Description, category, deadline.Format(time.RFC3339), now.Format(time.RFC3339)).Scan(&id)
		if err != nil {
			return nil, err
		}
	} else {
		query := `INSERT INTO markets (creator, resolver, title, description, category, deadline, total_yes_amount, total_no_amount, outcome, created_at)
		          VALUES (?, ?, ?, ?, ?, ?, 0, 0, 'PENDING', ?) RETURNING id`
		err := s.db.QueryRow(query, req.Creator, req.Resolver, req.Title, req.Description, category, deadline.Format(time.RFC3339), now.Format(time.RFC3339)).Scan(&id)
		if err != nil {
			return nil, err
		}
	}

	return &models.Market{
		ID:             id,
		Creator:        req.Creator,
		Resolver:       req.Resolver,
		Title:          req.Title,
		Description:    req.Description,
		Category:       category,
		Deadline:       deadline,
		TotalYesAmount: 0,
		TotalNoAmount:  0,
		Outcome:        models.OutcomePending,
		CreatedAt:      now,
	}, nil
}

func (s *TursoStore) UpsertMarketFromChain(m *models.Market) error {
	category := m.Category
	if category == "" {
		category = "Ecosystem"
	}
	outcome := m.Outcome
	if outcome == "" {
		outcome = models.OutcomePending
	}
	createdAt := m.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}

	query := `INSERT INTO markets (id, creator, resolver, title, description, category, deadline, total_yes_amount, total_no_amount, outcome, created_at)
	          VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	          ON CONFLICT(id) DO UPDATE SET
	            creator = CASE WHEN excluded.creator != '' THEN excluded.creator ELSE markets.creator END,
	            resolver = CASE WHEN excluded.resolver != '' THEN excluded.resolver ELSE markets.resolver END,
	            title = CASE WHEN excluded.title != '' THEN excluded.title ELSE markets.title END,
	            description = CASE WHEN excluded.description != '' THEN excluded.description ELSE markets.description END,
	            deadline = excluded.deadline`

	_, err := s.db.Exec(
		query,
		m.ID, m.Creator, m.Resolver, m.Title, m.Description, category,
		m.Deadline.UTC().Format(time.RFC3339), m.TotalYesAmount, m.TotalNoAmount,
		string(outcome), createdAt.UTC().Format(time.RFC3339),
	)
	return err
}

func (s *TursoStore) ResolveMarket(id uint64, outcome models.Outcome) (*models.Market, error) {
	if outcome != models.OutcomeYes && outcome != models.OutcomeNo && outcome != models.OutcomeInvalid {
		return nil, ErrInvalidOutcome
	}

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var currentOutcome string
	err = tx.QueryRow(`SELECT outcome FROM markets WHERE id = ?`, id).Scan(&currentOutcome)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if currentOutcome != string(models.OutcomePending) {
		return nil, ErrAlreadyResolved
	}

	now := time.Now().UTC()
	_, err = tx.Exec(
		`UPDATE markets SET outcome = ?, resolved_at = ? WHERE id = ?`,
		string(outcome), now.Format(time.RFC3339), id,
	)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	return s.GetMarket(id)
}

func (s *TursoStore) RecordBet(req models.PlaceBetRequest) (*models.Bet, error) {
	if req.Amount <= 0 {
		return nil, ErrInvalidAmount
	}
	if req.Outcome != models.OutcomeYes && req.Outcome != models.OutcomeNo {
		return nil, ErrInvalidOutcome
	}

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	// Enforce idempotency by tx_hash so indexer replays never double-count pools
	if req.TxHash != "" {
		var existingID string
		err = tx.QueryRow(`SELECT id FROM bets WHERE id = ?`, req.TxHash).Scan(&existingID)
		if err == nil {
			return nil, ErrDuplicateBet
		}
		if err != sql.ErrNoRows {
			return nil, err
		}
	}

	// Check market state and deadline
	var outcome string
	var deadlineStr string
	err = tx.QueryRow(`SELECT outcome, deadline FROM markets WHERE id = ?`, req.MarketID).Scan(&outcome, &deadlineStr)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	if outcome != string(models.OutcomePending) {
		return nil, ErrAlreadyClosed
	}
	if deadline, parseErr := time.Parse(time.RFC3339, deadlineStr); parseErr == nil && time.Now().After(deadline) {
		return nil, ErrAlreadyClosed
	}

	// Update pool amounts
	if req.Outcome == models.OutcomeYes {
		_, err = tx.Exec(`UPDATE markets SET total_yes_amount = total_yes_amount + ? WHERE id = ?`, req.Amount, req.MarketID)
	} else {
		_, err = tx.Exec(`UPDATE markets SET total_no_amount = total_no_amount + ? WHERE id = ?`, req.Amount, req.MarketID)
	}
	if err != nil {
		return nil, err
	}

	// Insert bet
	now := time.Now().UTC()
	_, err = tx.Exec(
		`INSERT INTO bets (id, market_id, user_address, outcome, amount, tx_hash, claimed, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, 0, ?)`,
		req.TxHash, req.MarketID, req.User, string(req.Outcome), req.Amount, req.TxHash, now.Format(time.RFC3339),
	)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	return &models.Bet{
		ID:        req.TxHash,
		MarketID:  req.MarketID,
		User:      req.User,
		Outcome:   req.Outcome,
		Amount:    req.Amount,
		TxHash:    req.TxHash,
		Claimed:   false,
		CreatedAt: now,
	}, nil
}

func (s *TursoStore) MarkPositionClaimed(marketID uint64, user string) (int64, error) {
	var outcome string
	err := s.db.QueryRow(`SELECT outcome FROM markets WHERE id = ?`, marketID).Scan(&outcome)
	if err == sql.ErrNoRows {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	if outcome == string(models.OutcomePending) {
		return 0, ErrNotResolved
	}

	res, err := s.db.Exec(
		`UPDATE bets SET claimed = 1 WHERE market_id = ? AND user_address = ? AND claimed = 0`,
		marketID, user,
	)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *TursoStore) GetUserBets(user string) ([]*models.Bet, error) {
	query := `SELECT id, market_id, user_address, outcome, amount, tx_hash, claimed, created_at
	          FROM bets WHERE user_address = ? ORDER BY created_at DESC`
	rows, err := s.db.Query(query, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	bets := make([]*models.Bet, 0)
	for rows.Next() {
		var b models.Bet
		var outcomeStr, createdAtStr string
		err := rows.Scan(
			&b.ID, &b.MarketID, &b.User, &outcomeStr, &b.Amount, &b.TxHash, &b.Claimed, &createdAtStr,
		)
		if err != nil {
			return nil, err
		}
		b.Outcome = models.Outcome(outcomeStr)
		b.CreatedAt, _ = time.Parse(time.RFC3339, createdAtStr)
		bets = append(bets, &b)
	}

	return bets, nil
}

func (s *TursoStore) GetIndexerCursor() (uint64, error) {
	var val string
	err := s.db.QueryRow(`SELECT value FROM sync_state WHERE key = 'last_ledger'`).Scan(&val)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return strconv.ParseUint(val, 10, 64)
}

func (s *TursoStore) SetIndexerCursor(ledger uint64) error {
	_, err := s.db.Exec(
		`INSERT INTO sync_state (key, value, updated_at) VALUES ('last_ledger', ?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		strconv.FormatUint(ledger, 10),
		time.Now().UTC().Format(time.RFC3339),
	)
	return err
}
