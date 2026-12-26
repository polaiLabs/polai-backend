# Changelog

All notable changes to **Polai Backend (Stellar Soroban Indexer & Go API)** will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [0.1.0] - 2026-12-26

### Added
- Background Soroban JSON-RPC event indexer (`internal/indexer`) with pure-Go XDR `ScVal` and StrKey decoding for `mkt_new`, `bet_new`, `mkt_res`, and `mkt_clm` events.
- Stellar StrKey CRC16-XMODEM validation (`G...` accounts, `C...` contracts), 64-character hex tx hash validation, optional on-chain `getTransaction` finality verification, and live `GET /api/stellar/network` telemetry (`internal/stellar`).
- Full prediction market REST API (`/api/markets`, `/api/markets/:id`, `/api/markets/:id/resolve`, `/api/markets/:id/claim`, `/api/bets`, `/api/positions`, `/api/positions/claim`, `/health`).
- Turso / libSQL persistence with auto-migrations (`markets`, `bets`, `sync_state`) plus thread-safe in-memory fallback seeded with Stellar ecosystem tracks.
- Race-tested unit suite (`go test -v -race ./...`), CI workflow, `SECURITY.md`, `.gitignore`, and contributor templates.
