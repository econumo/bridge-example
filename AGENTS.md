# For coding agents

This repository is a template for an Econumo bank bridge: a small HTTP server that reads
one bank and answers in the SimpleFIN protocol.

## Building a bridge for a bank

1. Read [PROTOCOL.md](PROTOCOL.md). It is the whole contract and it is language-agnostic.
2. Choose the path:
   - **Go:** copy this repository, replace `connector.go` (`ListAccounts`,
     `ListTransactions`, `ListPending`) and keep `main.go`, which already implements the protocol.
   - **Any other language:** implement the two requests of PROTOCOL.md yourself. Use
     `main.go` (about 180 lines) as the reference for the claim, the access password and
     the error answers.
3. Keep it small: no database, no CLI, settings from environment variables only.
4. Run the bridge, then run the check until every rule passes:

   ```sh
   BRIDGE_TOKEN=<token> go run github.com/econumo/bridge-example/check@latest http://localhost:8192
   ```

## Rules that are easy to get wrong

- Filter transactions by timestamp with an exclusive end, not by calendar day.
- Ids must be stable. If the bank has no transaction id, derive one from fields that never
  change, never from the position in a list or the time of the request.
- Return a row as booked only once it will no longer change; the rest are holds, sent with
  `"pending": true` and only when the request has `pending=1`. Always accept `pending=1`.
- Never put the token, the access password or the bank's credentials in a log line, an
  error body or a commit. Read them from the environment.
- Build the access URL from the request's `Host` header and `X-Forwarded-Proto`, not from a
  configured address.

## Working on this repository itself

- Standard library only. `go vet ./... && go test ./...` must pass.
- `main.go` knows nothing about a bank; `connector.go` knows nothing about the protocol.
- A change to the protocol goes into PROTOCOL.md, `main.go` and `check/` together.
