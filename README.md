# Polai: High-Performance Go Backend & Soroban Indexer

Real-time Soroban event indexing, market caching, and REST API service for the **Polai Prediction Market** on Stellar Soroban.

## Features
- **Live Soroban RPC Event Indexer**: Background poller decoding XDR contract events (`mkt_new`, `bet_new`, `mkt_res`, `mkt_clm`) with persisted ledger cursor and idempotent replay handling.
- **Turso libSQL + In-Memory Fallback**: Persistent SQLite/Turso storage with automatic schema migrations (`markets`, `bets`, `sync_state`) and seamless in-memory fallback for local development.
- **Full Market Lifecycle APIs**: Create markets, list with category filtering, record on-chain bets, settle markets with resolver/admin authorization, and sync claimed user payouts.
- **CORS & Health Telemetry**: Pre-configured CORS middleware and `/health` reporting database driver, contract ID, and live indexer sync status.

## API Endpoints
- `GET /health` - Server & Soroban indexer healthcheck
- `GET /api/markets?category=Crypto` - List markets with optional category filtering
- `GET /api/markets/:id` - Fetch detailed market data and current odds
- `POST /api/markets` - Create/mirror a prediction market
- `POST /api/markets/:id/resolve` - Record market resolution (`YES`, `NO`, `INVALID`)
- `POST /api/markets/:id/claim` - Mark a user's resolved market position as claimed
- `POST /api/bets` - Record user on-chain prediction bet (idempotent by `tx_hash`)
- `GET /api/positions?user={address}` - Fetch all open and resolved bets for a user
- `POST /api/positions/claim` - Mark a user's resolved market position as claimed

## Run & Test
```bash
# Run unit & race-detector tests
go test -v -race ./...

# Start server locally on :8080 (set CONTRACT_ID to enable live Soroban indexing)
CONTRACT_ID=CCK3DKDEZLS3LN2ROMBWSMTQKZTB7WADUWFYRGH4HYONVRFPMBOYYSDO go run cmd/server/main.go
```
