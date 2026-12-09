// Command check tests a running bridge against PROTOCOL.md, whatever
// language the bridge is written in.
//
//	BRIDGE_TOKEN=<token> go run ./check http://localhost:8192
//
// It sends only the requests Econumo sends, prints one line per rule and
// exits 1 when a rule fails. The token is read from the environment so it
// stays out of the shell history, and it is never printed.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const maxBody = 16 << 20

var (
	decimal   = regexp.MustCompile(`^-?\d+(\.\d+)?$`)
	tokenRule = regexp.MustCompile(`^[A-Za-z0-9._~-]{32,}$`)
)

type transaction struct {
	ID      string          `json:"id"`
	Posted  json.RawMessage `json:"posted"`
	Amount  string          `json:"amount"`
	Pending bool            `json:"pending"`
}

type account struct {
	ID           string        `json:"id"`
	Name         string        `json:"name"`
	Currency     string        `json:"currency"`
	Balance      string        `json:"balance"`
	Transactions []transaction `json:"transactions"`
}

type document struct {
	Errors   []string  `json:"errors"`
	Accounts []account `json:"accounts"`
}

type checker struct {
	base   *url.URL
	token  string
	client *http.Client
	failed int
}

func (c *checker) report(ok bool, rule, detail string) bool {
	mark := "PASS"
	if !ok {
		mark = "FAIL"
		c.failed++
	}
	line := mark + "  " + rule
	if !ok && detail != "" {
		line += ": " + strings.ReplaceAll(detail, c.token, "<token>")
	}
	fmt.Println(line)
	return ok
}

func (c *checker) do(method, target, user, pass string) (int, []byte, error) {
	req, err := http.NewRequest(method, target, nil)
	if err != nil {
		return 0, nil, err
	}
	if user != "" {
		req.SetBasicAuth(user, pass)
	}
	res, err := c.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	return res.StatusCode, body, err
}

func origin(u *url.URL) string {
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	return strings.ToLower(u.Scheme + "://" + u.Hostname() + ":" + port)
}

func (c *checker) claim() (*url.URL, bool) {
	wrong := strings.Repeat("x", 40)
	status, _, err := c.do(http.MethodPost, c.base.JoinPath("claim", wrong).String(), "", "")
	c.report(err == nil && status == http.StatusForbidden, "claim with a wrong token answers 403", describe(status, err))

	target := c.base.JoinPath("claim", c.token).String()
	status, body, err := c.do(http.MethodPost, target, "", "")
	if !c.report(err == nil && status == http.StatusOK, "claim with the token answers 200", describe(status, err)) {
		return nil, false
	}
	access, err := url.Parse(strings.TrimSpace(string(body)))
	if !c.report(err == nil, "claim answers one URL as plain text", "the body is not a URL") {
		return nil, false
	}
	_, hasPassword := access.User.Password()
	c.report(access.User.Username() != "" && hasPassword, "access URL has a user and a password", "")
	c.report(access.RawQuery == "" && access.Fragment == "", "access URL has no query or fragment", "")
	sameOrigin := c.report(origin(access) == origin(c.base), "access URL is on the bridge's own origin",
		"got "+origin(access)+", want "+origin(c.base)+" (check the Host and X-Forwarded-Proto headers your proxy sends)")
	password, _ := access.User.Password()
	c.report(password != c.token, "access password is not the token itself", "")

	status, again, err := c.do(http.MethodPost, target, "", "")
	c.report(err == nil && status == http.StatusOK && strings.TrimSpace(string(again)) != "", "claim can be repeated", describe(status, err))
	return access, sameOrigin
}

func describe(status int, err error) string {
	if err != nil {
		return err.Error()
	}
	return "status " + strconv.Itoa(status)
}

func (c *checker) accounts(access *url.URL, query url.Values) (document, bool, string) {
	user := access.User.Username()
	pass, _ := access.User.Password()
	bare := *access
	bare.User = nil
	target := bare.JoinPath("accounts").String() + "?" + query.Encode()
	status, body, err := c.do(http.MethodGet, target, user, pass)
	var doc document
	switch {
	case err != nil:
		return doc, false, err.Error()
	case status != http.StatusOK:
		return doc, false, "status " + strconv.Itoa(status)
	case len(body) > maxBody:
		return doc, false, "the response is over 16 MiB"
	case strings.Contains(string(body), c.token):
		return doc, false, "the response contains the token"
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return doc, false, "the response is not the expected JSON: " + err.Error()
	}
	if doc.Accounts == nil {
		return doc, false, `the JSON has no "accounts" array`
	}
	return doc, true, ""
}

func (c *checker) auth(access *url.URL) {
	bare := *access
	bare.User = nil
	target := bare.JoinPath("accounts").String() + "?balances-only=1"
	refused := func(status int, err error) bool {
		return err == nil && (status == http.StatusForbidden || status == http.StatusUnauthorized)
	}
	status, _, err := c.do(http.MethodGet, target, "", "")
	c.report(refused(status, err), "accounts without credentials answers 403 or 401", describe(status, err))
	status, _, err = c.do(http.MethodGet, target, access.User.Username(), strings.Repeat("0", 64))
	c.report(refused(status, err), "accounts with a wrong password answers 403 or 401", describe(status, err))
}

func (c *checker) accountRules(doc document) {
	seen := map[string]bool{}
	problem := ""
	for _, a := range doc.Accounts {
		key := strings.ToLower(a.ID)
		switch {
		case a.ID == "":
			problem = "an account has no id"
		case a.ID != strings.Join(strings.Fields(a.ID), " "):
			problem = "an account id has leading, trailing or repeated spaces"
		case seen[key]:
			problem = "two account ids are equal ignoring case"
		case a.Name == "":
			problem = "account " + a.ID + " has no name"
		case a.Currency == "":
			problem = "account " + a.ID + " has no currency"
		case !decimal.MatchString(a.Balance):
			problem = "account " + a.ID + " has a balance that is not a decimal string"
		}
		seen[key] = true
	}
	c.report(problem == "", "accounts have clean, unique ids, a name, a currency and a decimal balance", problem)
	c.report(len(doc.Accounts) > 0, "the bridge lists at least one account", "the account list is empty, so the transaction rules were checked against nothing")
}

func (c *checker) ranged(access *url.URL, start, end time.Time) (map[string]string, bool, string) {
	q := url.Values{}
	q.Set("start-date", strconv.FormatInt(start.Unix(), 10))
	q.Set("end-date", strconv.FormatInt(end.Unix(), 10))
	doc, ok, why := c.accounts(access, q)
	if !ok {
		return nil, false, why
	}
	rows := map[string]string{}
	for _, a := range doc.Accounts {
		for _, t := range a.Transactions {
			key := a.ID + "\x00" + t.ID
			posted, err := strconv.ParseInt(string(t.Posted), 10, 64)
			switch {
			case t.ID == "" || t.ID != strings.TrimSpace(t.ID):
				return nil, false, "account " + a.ID + " has a transaction id that is empty or has surrounding spaces"
			case rows[key] != "":
				return nil, false, "account " + a.ID + " repeats transaction id " + t.ID
			case err != nil:
				return nil, false, "transaction " + t.ID + ` has a "posted" that is not a whole number of Unix seconds`
			case posted < start.Unix() || posted >= end.Unix():
				return nil, false, "transaction " + t.ID + " is outside the requested bounds (start inclusive, end exclusive)"
			case !decimal.MatchString(t.Amount):
				return nil, false, "transaction " + t.ID + " has an amount that is not a signed decimal string"
			}
			if !t.Pending {
				rows[key] = string(t.Posted) + " " + t.Amount
			} else {
				rows[key] = "pending"
			}
		}
	}
	return rows, true, ""
}

func (c *checker) transactions(access *url.URL) {
	// The window ends a day ago so a row the bank books during the run does
	// not look like a changed answer.
	end := time.Now().Add(-24 * time.Hour).Truncate(time.Second)
	// An odd offset keeps the bounds off midnight, as a user's local midnight is.
	start := end.Add(-30*24*time.Hour - 7*time.Hour - 13*time.Minute)
	middle := start.Add(end.Sub(start) / 2)

	whole, ok, why := c.ranged(access, start, end)
	if !c.report(ok, "a 30-day range answers valid transactions inside its bounds", why) {
		return
	}
	again, ok, why := c.ranged(access, start, end)
	stable := ok
	if ok {
		for key, row := range whole {
			if row != "pending" && again[key] != row {
				stable, why = false, "transaction "+key[strings.Index(key, "\x00")+1:]+" changed or disappeared between two identical requests"
				break
			}
		}
	}
	c.report(stable, "booked transactions keep their id, time and amount between requests", why)

	first, ok1, why1 := c.ranged(access, start, middle)
	second, ok2, why2 := c.ranged(access, middle, end)
	split := ok1 && ok2
	why = why1 + why2
	if split {
		for key := range first {
			if _, both := second[key]; both {
				split, why = false, "a transaction is in both halves of a split range (the end must be exclusive)"
			}
		}
		for key := range whole {
			_, a := first[key]
			_, b := second[key]
			if split && !a && !b {
				split, why = false, "a transaction of the whole range is in neither half (filter by timestamp, not by day)"
			}
		}
		if split && len(first)+len(second) != len(whole) {
			split, why = false, "the two halves hold rows the whole range does not"
		}
	}
	c.report(split, "a range split in two gives the same rows as the whole", why)

	_, ok, why = c.ranged(access, end.Add(-400*24*time.Hour), end)
	c.report(ok, "a 400-day range is answered", why)
	c.pending(access)
}

// Econumo adds pending=1 to every transaction request it sends to a bridge,
// so a bridge with no holds to report must still answer it.
func (c *checker) pending(access *url.URL) {
	now := time.Now().Truncate(time.Second)
	q := url.Values{"pending": {"1"}}
	q.Set("start-date", strconv.FormatInt(now.Add(-3*24*time.Hour).Unix(), 10))
	q.Set("end-date", strconv.FormatInt(now.Add(24*time.Hour).Unix(), 10))
	doc, ok, why := c.accounts(access, q)
	if !c.report(ok, "a request with pending=1 is answered", why) {
		return
	}
	problem := ""
	for _, a := range doc.Accounts {
		booked, holds := map[string]bool{}, map[string]bool{}
		for _, t := range a.Transactions {
			if !t.Pending {
				booked[t.ID] = true
				continue
			}
			switch {
			case t.ID == "" || t.ID != strings.TrimSpace(t.ID):
				problem = "account " + a.ID + " has a hold whose id is empty or has surrounding spaces"
			case holds[t.ID]:
				problem = "account " + a.ID + " repeats hold id " + t.ID
			case !decimal.MatchString(t.Amount):
				problem = "hold " + t.ID + " has an amount that is not a signed decimal string"
			}
			holds[t.ID] = true
		}
		for id := range holds {
			if booked[id] {
				problem = "transaction " + id + " is both pending and booked in one answer"
			}
		}
	}
	c.report(problem == "", "holds have an id and an amount and are not also booked", problem)
}

func main() {
	token := os.Getenv("BRIDGE_TOKEN")
	if len(os.Args) != 2 || token == "" {
		fmt.Fprintln(os.Stderr, "usage: BRIDGE_TOKEN=<token> go run ./check <bridge address, e.g. http://localhost:8192>")
		os.Exit(2)
	}
	base, err := url.Parse(os.Args[1])
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		fmt.Fprintln(os.Stderr, "the bridge address must be an http:// or https:// URL")
		os.Exit(2)
	}
	c := &checker{base: base, token: token, client: &http.Client{
		Timeout: 2 * time.Minute,
		// Econumo never follows a redirect, so a redirect must fail here too.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}

	c.report(tokenRule.MatchString(token), "token is at least 32 characters from A-Z a-z 0-9 . _ ~ -", "")
	access, usable := c.claim()
	if access != nil && usable {
		c.auth(access)
		doc, ok, why := c.accounts(access, url.Values{"balances-only": {"1"}})
		if c.report(ok, "balances-only=1 answers the account list as JSON", why) {
			c.accountRules(doc)
			c.transactions(access)
		}
	}

	if c.failed > 0 {
		fmt.Printf("\n%d rule(s) failed. See PROTOCOL.md.\n", c.failed)
		os.Exit(1)
	}
	fmt.Println("\nAll rules passed.")
}
