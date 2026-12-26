# Contributing to Polai Backend (Stellar Soroban Indexer & API)

Thank you for contributing to **Polai on Stellar**! This Go service powers real-time Soroban RPC event indexing, Stellar StrKey & transaction verification, and REST APIs for the Polai Prediction Market on Stellar.

## Prerequisites
- [Go](https://go.dev/doc/install) (v1.23+)

## Local Development & Testing
```bash
# Clone the repository (default branch: dev)
git clone https://github.com/polaiLabs/polai-backend.git
cd polai-backend

# Verify formatting, static analysis, and race-tested unit tests
gofmt -d .
go vet ./...
go test -v -race ./...

# Start locally with live Stellar Testnet Soroban indexing
cp .env.example .env
go run cmd/server/main.go
```

## Pull Request & Stellar Wave Guidelines
We welcome contributors through the **Drips Wave (Stellar Wave)** program:

- Target all Pull Requests against the **`dev`** branch.
- Browse open issues tagged with **`Stellar Wave`** or **`good first issue`**.
- Validate all Stellar addresses (`G...`/`C...` StrKey + CRC16-XMODEM) and Soroban XDR event payloads with unit tests.
- Ensure `gofmt -d .`, `go vet ./...`, and `go test -v -race ./...` pass cleanly before requesting review.
