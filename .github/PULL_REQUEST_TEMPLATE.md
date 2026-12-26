## Summary
<!-- Briefly describe what this PR changes and why -->

## Linked Issue
Closes #

## Stellar / Soroban Impact
- [ ] All Stellar addresses validated with CRC16-XMODEM StrKey (`internal/stellar`)
- [ ] Soroban RPC indexer & store changes remain idempotent across replays
- [ ] No secrets or real `.env` credentials committed

## Verification Checklist
- [ ] `gofmt -d .` produces no diff
- [ ] `go vet ./...` passes
- [ ] `go test -v -race ./...` passes with new tests covering the change
- [ ] Targeting the `dev` branch
