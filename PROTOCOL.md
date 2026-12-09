# The bridge protocol

Everything a bridge must do, in any programming language. A bridge is an HTTP server that
answers two requests. This is all Econumo sends.

To test a bridge against this page, see [Check your bridge](#check-your-bridge).

## Settings

- `BRIDGE_TOKEN`: the secret the operator sets and each user pastes into Econumo. At least
  32 characters, all from `A-Z a-z 0-9 . _ ~ -`. Refuse to start otherwise. These characters
  never need escaping in a URL.
- A port to listen on. The example uses `PORT`, default 8192.
- Whatever the bank needs (an API key, say), also from environment variables.

A bridge needs no database. One bridge instance serves one person's bank feed.

## 1. Claim

`POST /claim/<token>` with an empty body.

- If `<token>` equals `BRIDGE_TOKEN`, answer 200 with the **access URL** as plain text and
  nothing else, for example `http://bridge:<password>@bridge.example.com:8192`.
- A wrong token gets 403. Econumo tells the user the token was rejected.
- Any other error status means "temporarily unavailable".

The access URL:

- is on the same origin (scheme, host, port) as the address the operator put in
  `ECONUMO_IMPORT_BRIDGES`. Build it from the request's `Host` header. The scheme is `https`
  when the request came over TLS or the first value of `X-Forwarded-Proto` is `https`,
  otherwise `http`;
- has a user and a password, and no query or fragment;
- carries a password that is not the token. Derive it from the token (the example uses
  HMAC-SHA256 of a fixed string, keyed by the token, in hex), so nothing is stored, the
  claim can be repeated, and the access URL cannot be used to claim again.

Compare the token in constant time.

## 2. Accounts

`GET <access URL>/accounts` with Basic authentication from the access URL's user and
password.

Query parameters:

- `balances-only=1`: answer the account list with no transactions.
- otherwise `start-date` and `end-date`, both Unix seconds. Return every booked transaction
  with `start-date <= posted < end-date` and no other booked transaction. The end is exclusive. Filter by
  the timestamp, not by the day: Econumo asks from the user's local midnight, which is
  rarely midnight in UTC.

- `pending=1`: Econumo adds it to every transaction request. **A bridge must accept it.**
  A bridge that can see the bank's holds (purchases shown but not booked yet) adds them to
  `transactions` with `"pending": true`; a bridge that cannot ignores the parameter. See
  [Pending rows](#pending-rows).

Econumo asks for at most 400 days at a time. A bridge may answer 400 to a malformed or much
longer range.

Errors:

- A missing or wrong user or password gets 403 (401 works too). Econumo asks the user to
  reconnect.
- Any other error status means "temporarily unavailable"; Econumo tries again later. Use
  one (502, say) when the bank cannot be reached.
- Econumo never follows a redirect.

A 200 answer is JSON:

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

| Field | Meaning |
|---|---|
| `errors` | Strings shown to the user as warnings. Empty when all is well. |
| `org.name` | The bank's name. |
| account `id` | The bank's stable id for the account. |
| `name` | The account's name as the user knows it. |
| `currency` | ISO 4217 code. |
| `balance` | Decimal string, for example `"1520.37"`. |
| transaction `id` | The bank's stable id for the transaction. |
| `posted` | Unix seconds, a whole number. |
| `amount` | Signed decimal string. Negative is money out. |
| `description`, `payee` | Free text. Either may be empty. |
| `pending` | `true` marks a hold; see [Pending rows](#pending-rows). Return a row as booked only when it will no longer change. |

## Pending rows

Optional. Econumo shows them on the account as "Pending at bank" so the user sees that sync
works; it counts them nowhere and imports the purchase when the bank books it.

```json
{ "id": "hold-8841", "posted": 0, "transacted_at": 1772352000, "amount": "-4.50",
  "description": "Card payment", "payee": "Corner Coffee", "pending": true }
```

- Return them only when the request has `pending=1`.
- Return the holds the bank shows **now**, whatever the date range. Econumo treats the
  answer as the full list: a hold you stop returning disappears from Econumo.
- `posted` may be 0. `transacted_at` (Unix seconds) is when the purchase was made, if known.
- The id may differ from the booked row's id, and the amount may change. Econumo does not
  pair them.
- Never return the same id as both pending and booked in one answer.
- Econumo keeps at most 200 holds per account.

## Rules

- Account ids never change. They have no leading, trailing or repeated spaces, and they are
  unique ignoring case.
- Transaction ids never change. They have no leading or trailing spaces, and they are
  unique within their account. If the bank gives no id, build one from fields that never
  change.
- A booked transaction keeps its id, time and amount. Econumo imports a row once and
  recognizes it by its id afterwards.
- Every transaction is inside the requested bounds.
- Every response is under 16 MiB.
- No response or error text contains a secret. The one exception is the access URL in the
  claim answer. Error bodies are fixed texts: nothing from the request, the token or the
  bank's reply.

## Behind a proxy

If a proxy in front of the bridge handles HTTPS, it must send `X-Forwarded-Proto: https`
and pass the original `Host` header. Otherwise the bridge hands out an access URL on
another origin and Econumo refuses it.

## Check your bridge

`check/` is a small program that sends these requests to a running bridge and reports each
rule as PASS or FAIL. It works for a bridge in any language and needs only Go:

```sh
BRIDGE_TOKEN=<your token> go run github.com/econumo/bridge-example/check@latest http://localhost:8192
```

From a copy of this repository: `BRIDGE_TOKEN=<your token> go run ./check http://localhost:8192`.

It reads real data through the bridge, so run it against your own bank feed. It never
prints the token. It exits 1 when a rule fails.

It cannot see that an id stays the same over weeks, or that the bank's amounts are right.
Those stay yours to check.
