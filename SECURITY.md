# Security Policy — Polai Backend (Stellar Soroban Indexer & API)

## Supported Versions
Only the latest release on `dev` / `main` is actively maintained with security updates.

## Reporting a Vulnerability
If you discover a security vulnerability (StrKey validation bypass, SQL injection, authentication bypass, indexer DoS, or CORS misconfiguration):

1. **Do not** open a public GitHub issue containing exploit details.
2. Report privately via GitHub Security Advisories on [`polaiLabs/polai-backend`](https://github.com/polaiLabs/polai-backend/security/advisories/new).
3. Include reproduction steps, affected endpoint or package, and estimated impact.

## Built-In Security Controls
- **Stellar StrKey Checksum Verification**: All `G...` account and `C...` contract addresses are Base32-decoded and validated against CRC16-XMODEM checksums.
- **Parameterized SQL Queries**: All Turso/libSQL reads and writes use parameterized prepared statements inside ACID transactions.
- **Idempotent Bet Indexing**: Duplicate transaction hashes are rejected so replayed Soroban events cannot inflate parimutuel pools.
- **No Committed Secrets**: Environment credentials (`DATABASE_URL`, `TURSO_AUTH_TOKEN`) are injected exclusively via runtime environment variables.
