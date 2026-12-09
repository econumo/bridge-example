package main

// This file is the connector: the only part of the bridge that knows about a
// bank. It serves made-up data for a fictional "Example Bank".
//
// To connect a real bank, replace this file and keep main.go:
//   - ListAccounts returns the accounts the bank token can see. Account ids
//     must stay the same from one call to the next, carry no leading,
//     trailing or repeated spaces, and be unique ignoring case.
//   - ListTransactions returns one account's booked transactions with
//     from <= Posted < to. Filter on the timestamp, not on the day: Econumo
//     asks from the user's local midnight, which is rarely a UTC midnight.
//     Transaction ids must stay the same between calls, carry no surrounding
//     spaces, and be unique within the account.
//   - Read the bank's own settings (an API token, say) from environment
//     variables. Never put a secret in a returned error: main.go keeps errors
//     out of responses, but your logs may not.

import (
	"context"
	"errors"
	"fmt"
	"time"
)

type Account struct {
	ID, Name, Currency, Balance, Org string
}

type Transaction struct {
	ID                 string
	Posted             time.Time
	Amount             string // signed decimal, negative = money out
	Payee, Description string
}

var errUnknownAccount = errors.New("unknown account")

// now is a variable so tests can set the clock.
var now = time.Now

func ListAccounts(ctx context.Context) ([]Account, error) {
	return []Account{
		{ID: "checking", Name: "Checking", Currency: "USD", Balance: "1520.37", Org: "Example Bank"},
		{ID: "savings", Name: "Savings", Currency: "USD", Balance: "8200.00", Org: "Example Bank"},
	}, nil
}

var checkingRows = [5]struct{ amount, payee, description string }{
	{"-4.50", "Corner Coffee", "Card payment"},
	{"-62.18", "Green Grocer", "Card payment"},
	{"-35.00", "City Transit", "Monthly pass top-up"},
	{"-12.99", "Streamly", "Subscription"},
	{"2450.00", "Acme Corp", "Salary"},
}

// ListTransactions makes one candidate row per UTC day the range touches and
// keeps the rows inside [from, to), so the answer depends only on the bounds
// and the clock. A row is never later than now: today's row is posted at noon
// UTC or now, whichever is earlier, and later days have none.
func ListTransactions(ctx context.Context, accountID string, from, to time.Time) ([]Transaction, error) {
	if accountID != "checking" && accountID != "savings" {
		return nil, fmt.Errorf("list transactions: %w", errUnknownAccount)
	}
	from, to = from.UTC(), to.UTC()
	current := now().UTC().Truncate(time.Second)
	var out []Transaction
	day := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.UTC)
	for ; day.Before(to) && !day.After(current); day = day.AddDate(0, 0, 1) {
		posted := day.Add(12 * time.Hour)
		if posted.After(current) {
			posted = current
		}
		var tx Transaction
		if accountID == "checking" {
			row := checkingRows[day.YearDay()%len(checkingRows)]
			tx = Transaction{
				ID:          "checking-" + day.Format("20060102"),
				Posted:      posted,
				Amount:      row.amount,
				Payee:       row.payee,
				Description: row.description,
			}
		} else {
			if day.Day() != 1 {
				continue
			}
			tx = Transaction{
				ID:          "savings-" + day.Format("20060102"),
				Posted:      posted,
				Amount:      "100.00",
				Payee:       "Transfer",
				Description: "Monthly saving",
			}
		}
		if !posted.Before(from) && posted.Before(to) {
			out = append(out, tx)
		}
	}
	return out, nil
}
