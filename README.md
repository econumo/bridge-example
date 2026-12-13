# Econumo bridge example

A tiny bank bridge for [Econumo](https://github.com/econumo/econumo). Copy it to connect a bank
that SimpleFIN does not cover.

## What a bridge is

Econumo can import transactions from [SimpleFIN](https://www.simplefin.org/). A bridge is a
small service you run yourself that speaks the same protocol for another bank. Econumo talks
to it exactly as it talks to SimpleFIN.

This repository is a working bridge for a made-up bank, "Example Bank". Checking gets one
transaction a day and Savings one a month, each booked at 12:00 UTC. Before that time the
day's row is a pending hold (sent when Econumo asks for holds); a booked row never changes. Use it to try the setup,
then replace the fake bank with a real one.

The code is small on purpose: one Go package, the standard library only, about 300 lines.

## Quick start

1. Make a token. It is the secret you will paste into Econumo:

   ```sh
   openssl rand -hex 32
   ```

2. Run the bridge with that token:

   ```sh
   BRIDGE_TOKEN=<your token> go run .
   ```

   It listens on port 8192. Set `PORT` to use another port.

3. Tell Econumo where the bridge is. Add this to Econumo's settings and restart it:

   ```sh
   ECONUMO_IMPORT_BRIDGES=Example=http://localhost:8192
   ```

   The part before `=` is the name people see. The part after is the address Econumo uses
   to reach the bridge. You can list up to 10 bridges, separated by commas.

   `localhost` works only when Econumo runs on the same machine and not in Docker. Inside a
   container, `localhost` is the container itself. If Econumo runs in Docker, use an
   address its container can reach, such as the bridge's service name on a shared Compose
   network. See [With Docker Compose](#with-docker-compose).

4. In Econumo, open Settings. A row named "Example" is under SimpleFIN. Open it and paste
   the token from step 1. The rest works as it does for SimpleFIN.

### With Docker Compose

`compose.example.yml` runs Econumo and the bridge together. Inside Compose, Econumo reaches
the bridge at `http://bridge:8192`.

Bridges need an Econumo version that supports `ECONUMO_IMPORT_BRIDGES`. No published
release has it yet, so build an image from Econumo source that supports it and name it in
`ECONUMO_IMAGE`. The commands below build the default branch; check out a branch or tag
that has `ECONUMO_IMPORT_BRIDGES` if the default branch does not have it yet:

```sh
git clone https://github.com/econumo/econumo
docker build -f econumo/deployment/docker/Dockerfile -t econumo:bridges econumo

export ECONUMO_IMAGE=econumo:bridges
export BRIDGE_TOKEN=$(openssl rand -hex 32)
docker compose -f compose.example.yml up -d --build
echo "$BRIDGE_TOKEN"
```

Open http://localhost:8181, create an account, and paste the token in Settings, "Example".

The plain `docker build -t bridge-example .` builds the bridge image on its own.

## Writing a connector

Copy this repository. Replace `connector.go` and keep `main.go`.

`connector.go` has three functions:

- `ListAccounts` returns the accounts the bank shows.
- `ListTransactions` returns one account's booked transactions between two moments.
- `ListPending` returns the account's holds: purchases the bank shows but has not booked.
  Return nothing if the bank has no such data.

`main.go` does the rest: the token check, the protocol, and the JSON. Nothing in it knows
about a bank.

Read the bank's own settings, such as its API token, from environment variables.

Filter transactions by their timestamp, not by their day. Econumo asks from the user's
local midnight, which is rarely midnight in UTC. Return every row with
`from <= Posted < to`, and nothing else.

Run the tests while you work:

```sh
go vet ./... && go test ./...
```

## In another language

A bridge does not have to be written in Go. [PROTOCOL.md](PROTOCOL.md) is the whole
contract: two requests, one JSON answer and a short list of rules. Implement it in any
language; `main.go` shows one way.

## Check your bridge

`check/` tests a running bridge, in any language, against PROTOCOL.md and prints PASS or
FAIL for each rule:

```sh
BRIDGE_TOKEN=<your token> go run ./check http://localhost:8192
```

Without a copy of this repository:

```sh
BRIDGE_TOKEN=<your token> go run github.com/econumo/bridge-example/check@latest http://localhost:8192
```

Using a coding agent? Point it at [AGENTS.md](AGENTS.md).

## A setup token for other SimpleFIN clients

Econumo accepts the bare `BRIDGE_TOKEN`. Other SimpleFIN apps expect a standard setup token:
the claim URL in Base64. Make one like this:

```sh
printf '%s' "https://bridge.example.com/claim/$BRIDGE_TOKEN" | base64
```

This works as written, because the token rule leaves nothing to escape.

## Security notes

- One bridge, one bank feed, one token. You, the operator, set the token.
- Changing `BRIDGE_TOKEN` cuts every connection off. Each user then pastes the new token.
- Over plain `http://`, anyone on that network can read the token and the access URL. Keep
  the bridge on a private network or put it behind HTTPS.
- If a proxy in front of the bridge handles HTTPS, it must send `X-Forwarded-Proto: https`.
  Otherwise the bridge hands out an `http://` access URL and Econumo refuses it.
  It must also pass the original `Host` header, because the access URL is built from it.
- A second person's bank is a second bridge instance, with its own token and its own entry
  in `ECONUMO_IMPORT_BRIDGES`.

## Community bridges

The list of bridges people have written for real banks lives in
[Econumo's README](https://github.com/econumo/econumo#community-bridges).
Wrote one? Make sure the check passes, then
[open an issue in econumo/econumo](https://github.com/econumo/econumo/issues/new?title=Community%20bridge%3A%20&body=Bank%20or%20service%3A%0ACountry%3A%0ARepository%3A%0A) with the bank or service,
the country, and a link to your repository. This repository is only an
example to copy, so it doesn't take pull requests.

## License

MIT. See [LICENSE](LICENSE).
