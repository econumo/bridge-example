# Econumo bridge example

A tiny bank bridge for [Econumo](https://github.com/econumo/econumo). Copy it to connect a bank
that SimpleFIN does not cover.

## What a bridge is

Econumo can import transactions from [SimpleFIN](https://www.simplefin.org/). A bridge is a
small service you run yourself that speaks the same protocol for another bank. Econumo talks
to it exactly as it talks to SimpleFIN.

This repository is a working bridge for a made-up bank, "Example Bank". Checking gets one
transaction a day and Savings one a month, each posted at 12:00 UTC and shown only once that
time has passed, so a row never changes after Econumo has seen it. Use it to try the setup,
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

`connector.go` has two functions:

- `ListAccounts` returns the accounts the bank shows.
- `ListTransactions` returns one account's transactions between two moments.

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

## Protocol rules

A bridge answers two requests. This is all Econumo sends.

**Claim.** `POST /claim/<token>` with an empty body.

- If the token matches `BRIDGE_TOKEN`, answer 200 with the access URL as plain text, for
  example `http://bridge:<password>@bridge:8192`. The address is the one the request came
  to. It must be on the same origin as the address in `ECONUMO_IMPORT_BRIDGES`, with a user
  and a password, and with no query or fragment.
- A wrong token gets 403. Econumo tells the user the token was rejected.
- Any other error status means "temporarily unavailable".
- The claim can be repeated. The password is derived from the token, so nothing is stored.

**Accounts.** `GET /accounts` with Basic authentication built from the access URL's user and
password.

- `balances-only=1` asks for the account list without transactions.
- Otherwise `start-date` and `end-date` are Unix seconds. The end is exclusive. Econumo
  asks for at most 400 days at a time. This bridge answers 400 when the end is before the
  start or the span is over 500 days.
- A wrong user or password gets 403 (401 works too). Econumo asks the user to reconnect.
- Any other error status means "temporarily unavailable".
- Econumo never follows a redirect.

The answer is JSON:

```json
{
  "errors": [],
  "accounts": [
    {
      "org": { "name": "Example Bank" },
      "id": "checking",
      "name": "Checking",
      "currency": "USD",
      "balance": "1520.37",
      "transactions": [
        {
          "id": "checking-20260301",
          "posted": 1772366400,
          "amount": "-4.50",
          "description": "Card payment",
          "payee": "Corner Coffee",
          "pending": false
        }
      ]
    }
  ]
}
```

`amount` is a signed decimal string: negative is money out. Econumo skips rows with
`"pending": true`. Strings in `errors` are shown to the user as warnings.

Rules a bridge must follow:

- One bridge instance serves one person's bank feed.
- Account ids never change. They have no leading, trailing or repeated spaces, and they are
  unique ignoring case.
- Transaction ids never change. They have no leading or trailing spaces, and they are
  unique within their account.
- Every transaction is inside the requested bounds.
- Every response is under 16 MiB.
- No response or error text contains a secret. The one exception is the access URL in the
  claim answer.
- `BRIDGE_TOKEN` is at least 32 characters, all from `A-Z a-z 0-9 . _ ~ -`. The bridge
  refuses to start otherwise. These characters never need escaping in a URL.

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

Bridges people have written for real banks:

- None yet.

Wrote one? Open a pull request that adds a line here: the bank or service, the country, and
a link to your repository.

## License

MIT. See [LICENSE](LICENSE).
