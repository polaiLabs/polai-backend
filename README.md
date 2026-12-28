<p align="left">
  <img src="./.github/assets/polai-logo.svg" alt="Polai on Stellar" width="64" height="64" />
</p>

# Polai on Stellar — Soroban RPC Indexer & Go API

[![Backend CI](https://github.com/polaiLabs/polai-backend/actions/workflows/ci.yml/badge.svg?branch=dev)](https://github.com/polaiLabs/polai-backend/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-fdda24.svg)](./LICENSE)
[![Built on Stellar Soroban](https://img.shields.io/badge/Built%20on-Stellar%20Soroban-000000.svg?logo=stellar)](https://stellar.org/soroban)

Real-time **Stellar Soroban** event indexing, Stellar StrKey & transaction verification, and REST API service for **Polai Prediction Markets on Stellar**.

## Architecture on Stellar
```mermaid
flowchart LR
  RPC["Stellar Soroban RPC\n(getLatestLedger / getEvents / getTransaction)"] -->|XDR ScVal Polling| IDX["internal/indexer\n(Pure-Go XDR & StrKey Decoder)"]
  IDX -->|Idempotent Writes + Ledger Cursor| DB["Turso libSQL / Memory Store"]
  API["REST API + StrKey Validator\n(internal/handlers & internal/stellar)"] -->|Read / Write| DB
  API -->|Live Network Telemetry| RPC
  UI["polai-frontend\n(Next.js + Freighter/Albedo/xBull)"] --> API
```

## Stellar-Native Features
- **Live Soroban RPC Event Indexer (`internal/indexer`)**: Polls Soroban RPC, decodes base64 XDR `ScVal` tuples and Stellar StrKey (`G...` / `C...`) addresses, and indexes `mkt_new`, `bet_new`, `mkt_res`, and `mkt_clm` with persisted `sync_state` ledger cursors and replay idempotency.
- **Stellar StrKey & TX Verification (`internal/stellar`)**: Enforces CRC16-XMODEM StrKey checksum validation on every Stellar account/contract address, validates 64-char hex Stellar tx hashes, and supports live Soroban `getTransaction` finality verification (`VERIFY_ONCHAIN_TX=true`).
- **Live Stellar Network Telemetry (`GET /api/stellar/network`)**: Reports Stellar network passphrase, Soroban RPC health, latest ledger sequence, Stellar protocol version, contract ID, collateral SAC token, and indexer sync state.
- **Turso libSQL + In-Memory Fallback**: Auto-migrates `markets`, `bets`, and `sync_state` tables with Stellar ecosystem market tracks (`Protocol`, `Soroban DeFi`, `Ecosystem`, `Anchors & RWA`).

## API Endpoints
- `GET /health` — Service & Soroban indexer healthcheck
- `GET /api/stellar/network` — Live Stellar network, Soroban RPC ledger height, and protocol version
- `GET /api/markets?category=Protocol` — List Stellar markets with optional category filter
- `GET /api/markets/:id` — Fetch detailed market pool & odds
- `POST /api/markets` — Register/mirror a Stellar market (validates `G...`/`C...` StrKey addresses)
- `POST /api/markets/:id/resolve` — Record market resolution (`YES`, `NO`, `INVALID`) by authorized resolver/admin
- `POST /api/markets/:id/claim` & `POST /api/positions/claim` — Sync claimed escrow payouts
- `POST /api/bets` — Record Stellar on-chain bet (validates StrKey + 64-char tx hash, idempotent)
- `GET /api/positions?user={G...}` — Query all open and settled positions for a Stellar account

## Run & Test
```bash
# Run race-tested unit suite (store, handlers, Stellar StrKey/RPC, Soroban XDR indexer)
go test -v -race ./...

# Start locally connected to live Stellar Testnet Soroban contract
CONTRACT_ID=CBKKIIGUXVIZIUTTLGDF4M3AQB3724RHIWDG62T3MS7MVCAJPJVDX73L go run cmd/server/main.go
```
