package main

import (
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

const testToken = "0123456789abcdef0123456789abcdef"

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadSettings(t *testing.T) {
	if _, err := loadSettings(env(nil)); err == nil {
		t.Fatal("missing token: want an error")
	}
	bad := []string{
		strings.Repeat("a", 31),
		strings.Repeat("a", 20) + "/" + strings.Repeat("b", 19),
		strings.Repeat("a", 20) + " " + strings.Repeat("b", 19),
		strings.Repeat("a", 20) + "+" + strings.Repeat("b", 19),
		strings.Repeat("a", 20) + "=" + strings.Repeat("b", 19),
	}
	for _, tok := range bad {
		_, err := loadSettings(env(map[string]string{"BRIDGE_TOKEN": tok}))
		if err == nil {
			t.Fatalf("token %q: want an error", tok)
		}
		if strings.Contains(err.Error(), tok) {
			t.Fatalf("error echoes the token: %v", err)
		}
	}
	for _, tok := range []string{testToken, "Ab0._~-Ab0._~-Ab0._~-Ab0._~-Ab0._~-"} {
		s, err := loadSettings(env(map[string]string{"BRIDGE_TOKEN": tok}))
		if err != nil {
			t.Fatalf("token %q: %v", tok, err)
		}
		if s.token != tok {
			t.Fatalf("token = %q", s.token)
		}
		if s.port != "8192" {
			t.Fatalf("port = %q, want 8192", s.port)
		}
	}
	s, err := loadSettings(env(map[string]string{"BRIDGE_TOKEN": testToken, "PORT": "9000"}))
	if err != nil || s.port != "9000" {
		t.Fatalf("PORT: got %q, %v", s.port, err)
	}
}

func do(t *testing.T, h http.Handler, req *http.Request) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	body, _ := io.ReadAll(rec.Result().Body)
	return rec.Code, string(body)
}

func claimRequest(path string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, "http://bridge:8192"+path, http.NoBody)
	req.Host = "bridge:8192"
	return req
}

func TestClaim_ReturnsAccessURLForTheRequestHost(t *testing.T) {
	code, body := do(t, newHandler(testToken), claimRequest("/claim/"+testToken))
	if code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	want := "http://bridge:" + accessPassword(testToken) + "@bridge:8192"
	if body != want {
		t.Fatalf("body %q, want %q", body, want)
	}
}

func TestClaim_HTTPSBehindProxy(t *testing.T) {
	req := claimRequest("/claim/" + testToken)
	req.Header.Set("X-Forwarded-Proto", "https")
	_, body := do(t, newHandler(testToken), req)
	if !strings.HasPrefix(body, "https://bridge:") {
		t.Fatalf("body %q, want https", body)
	}
}

func TestClaim_WrongToken(t *testing.T) {
	code, body := do(t, newHandler(testToken), claimRequest("/claim/"+strings.Repeat("f", 32)))
	if code != http.StatusForbidden || body != "forbidden" {
		t.Fatalf("got %d %q", code, body)
	}
}

func TestClaim_IsRepeatable(t *testing.T) {
	h := newHandler(testToken)
	_, first := do(t, h, claimRequest("/claim/"+testToken))
	code, second := do(t, h, claimRequest("/claim/"+testToken))
	if code != http.StatusOK || first != second {
		t.Fatalf("second claim %d %q, first %q", code, second, first)
	}
}

func TestClaim_TokenWithEveryAllowedPunctuation(t *testing.T) {
	tok := "Ab0._~-Ab0._~-Ab0._~-Ab0._~-Ab0._~-"
	code, _ := do(t, newHandler(tok), claimRequest("/claim/"+tok))
	if code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
}

func TestClaim_EscapedGarbageIsRejected(t *testing.T) {
	code, _ := do(t, newHandler(testToken), claimRequest("/claim/"+url.PathEscape("a/b+c=d?e#f g")))
	if code != http.StatusForbidden {
		t.Fatalf("status %d, want 403", code)
	}
}

func TestClaim_GetIs405(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/claim/"+testToken, nil)
	code, _ := do(t, newHandler(testToken), req)
	if code != http.StatusMethodNotAllowed {
		t.Fatalf("status %d", code)
	}
}

func TestAccessPassword_IsNotTheToken(t *testing.T) {
	p := accessPassword(testToken)
	if p == testToken {
		t.Fatal("access password equals the token")
	}
	if b, err := hex.DecodeString(p); err != nil || len(p) != 64 || len(b) != 32 {
		t.Fatalf("not 64 hex characters: %q", p)
	}
	if accessPassword(testToken) != p {
		t.Fatal("not stable")
	}
}

func accountsRequest(query string, user, pass string, auth bool) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/accounts?"+query, nil)
	if auth {
		req.SetBasicAuth(user, pass)
	}
	return req
}

func TestAccounts_WrongCredential(t *testing.T) {
	h := newHandler(testToken)
	cases := []*http.Request{
		accountsRequest("balances-only=1", "", "", false),
		accountsRequest("balances-only=1", "someone", accessPassword(testToken), true),
		accountsRequest("balances-only=1", "bridge", testToken, true),
	}
	for i, req := range cases {
		code, body := do(t, h, req)
		if code != http.StatusForbidden || body != "forbidden" {
			t.Fatalf("case %d: %d %q", i, code, body)
		}
	}
}

type wireDoc struct {
	Errors   []string `json:"errors"`
	Accounts []struct {
		Org struct {
			Name string `json:"name"`
		} `json:"org"`
		ID           string `json:"id"`
		Name         string `json:"name"`
		Currency     string `json:"currency"`
		Balance      string `json:"balance"`
		Transactions []struct {
			ID          string `json:"id"`
			Posted      int64  `json:"posted"`
			Transacted  int64  `json:"transacted_at"`
			Amount      string `json:"amount"`
			Description string `json:"description"`
			Payee       string `json:"payee"`
			Pending     bool   `json:"pending"`
		} `json:"transactions"`
	} `json:"accounts"`
}

func fetch(t *testing.T, query string) wireDoc {
	t.Helper()
	code, body := do(t, newHandler(testToken), accountsRequest(query, "bridge", accessPassword(testToken), true))
	if code != http.StatusOK {
		t.Fatalf("status %d %q", code, body)
	}
	var doc wireDoc
	if err := json.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if doc.Errors == nil || !strings.Contains(body, `"errors":[]`) {
		t.Fatalf("errors must be an empty array: %s", body)
	}
	return doc
}

func TestAccounts_BalancesOnly(t *testing.T) {
	doc := fetch(t, "balances-only=1")
	if len(doc.Accounts) != 2 {
		t.Fatalf("%d accounts", len(doc.Accounts))
	}
	for _, a := range doc.Accounts {
		if a.Transactions == nil || len(a.Transactions) != 0 {
			t.Fatalf("account %s: transactions %v", a.ID, a.Transactions)
		}
	}
}

func rangeQuery(from, to time.Time) string {
	return "start-date=" + strconv.FormatInt(from.Unix(), 10) + "&end-date=" + strconv.FormatInt(to.Unix(), 10)
}

func ids(doc wireDoc) map[string]bool {
	out := map[string]bool{}
	for _, a := range doc.Accounts {
		for _, tx := range a.Transactions {
			out[tx.ID] = true
		}
	}
	return out
}

func TestAccounts_BoundsAreTimestamps(t *testing.T) {
	at := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	got := ids(fetch(t, rangeQuery(at("2026-03-01T05:00:00Z"), at("2026-03-03T05:00:00Z"))))
	for _, id := range []string{"checking-20260301", "checking-20260302", "savings-20260301"} {
		if !got[id] {
			t.Fatalf("missing %s in %v", id, got)
		}
	}
	for id := range got {
		if strings.Contains(id, "20260303") {
			t.Fatalf("unexpected %s", id)
		}
	}

	got = ids(fetch(t, rangeQuery(at("2026-03-01T13:00:00Z"), at("2026-03-03T05:00:00Z"))))
	if got["checking-20260301"] || got["savings-20260301"] {
		t.Fatalf("rows posted before start-date present: %v", got)
	}

	got = ids(fetch(t, rangeQuery(at("2026-03-01T05:00:00Z"), at("2026-03-02T12:00:00Z"))))
	if got["checking-20260302"] {
		t.Fatal("row posted at end-date present")
	}
	got = ids(fetch(t, rangeQuery(at("2026-03-01T05:00:00Z"), at("2026-03-02T12:00:01Z"))))
	if !got["checking-20260302"] {
		t.Fatal("row posted one second before end-date absent")
	}
}

func TestAccounts_MissingDates(t *testing.T) {
	h := newHandler(testToken)
	pass := accessPassword(testToken)
	for _, q := range []string{"", "start-date=1", "end-date=1", "start-date=x&end-date=1", "start-date=1&end-date=2.5"} {
		code, body := do(t, h, accountsRequest(q, "bridge", pass, true))
		if code != http.StatusBadRequest || body != "bad request" {
			t.Fatalf("query %q: %d %q", q, code, body)
		}
	}
}

func TestAccounts_ResponseShape(t *testing.T) {
	start := time.Date(2026, 1, 10, 7, 30, 0, 0, time.UTC)
	end := start.AddDate(0, 2, 0)
	doc := fetch(t, rangeQuery(start, end))
	amount := regexp.MustCompile(`^-?[0-9]+\.[0-9]{2}$`)
	rows := 0
	for _, a := range doc.Accounts {
		if a.ID == "" || a.Name == "" || a.Currency == "" || a.Balance == "" || a.Org.Name == "" {
			t.Fatalf("incomplete account %+v", a)
		}
		for _, tx := range a.Transactions {
			rows++
			if tx.Posted < start.Unix() || tx.Posted >= end.Unix() {
				t.Fatalf("%s posted %d outside [%d, %d)", tx.ID, tx.Posted, start.Unix(), end.Unix())
			}
			if !amount.MatchString(tx.Amount) {
				t.Fatalf("%s amount %q", tx.ID, tx.Amount)
			}
			if tx.Pending {
				t.Fatalf("%s pending", tx.ID)
			}
		}
	}
	if rows == 0 {
		t.Fatal("no rows")
	}
}

func TestUnknownPath(t *testing.T) {
	code, _ := do(t, newHandler(testToken), httptest.NewRequest(http.MethodGet, "/nope", nil))
	if code != http.StatusNotFound {
		t.Fatalf("status %d", code)
	}
}

func TestClaim_ForwardedProtoList(t *testing.T) {
	for value, want := range map[string]string{
		"https, http": "https://",
		"HTTPS":       "https://",
		" https ":     "https://",
		"http, https": "http://",
		"":            "http://",
	} {
		req := claimRequest("/claim/" + testToken)
		if value != "" {
			req.Header.Set("X-Forwarded-Proto", value)
		}
		_, body := do(t, newHandler(testToken), req)
		if !strings.HasPrefix(body, want) {
			t.Fatalf("X-Forwarded-Proto %q: body %q, want %s", value, body, want)
		}
	}
}

func TestAccounts_BadRange(t *testing.T) {
	h := newHandler(testToken)
	pass := accessPassword(testToken)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, to := range []time.Time{start.Add(-time.Second), start.AddDate(0, 0, maxRangeDays).Add(time.Second)} {
		code, body := do(t, h, accountsRequest(rangeQuery(start, to), "bridge", pass, true))
		if code != http.StatusBadRequest || body != "bad request" {
			t.Fatalf("end %v: %d %q", to, code, body)
		}
	}
	code, _ := do(t, h, accountsRequest("start-date=-9223372036854775808&end-date=9223372036854775807", "bridge", pass, true))
	if code != http.StatusBadRequest {
		t.Fatalf("overflowing range: %d", code)
	}
	code, _ = do(t, h, accountsRequest(rangeQuery(start, start.AddDate(0, 0, 400)), "bridge", pass, true))
	if code != http.StatusOK {
		t.Fatalf("400-day range: %d", code)
	}
}

func TestAccounts_HoldsOnlyWhenAsked(t *testing.T) {
	defer func(saved func() time.Time) { now = saved }(now)
	morning := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	query := "start-date=" + strconv.FormatInt(morning.AddDate(0, 0, -3).Unix(), 10) + "&end-date=" + strconv.FormatInt(morning.AddDate(0, 0, 1).Unix(), 10)
	holds := func(q string) (pending, booked []string) {
		for _, tx := range fetch(t, q).Accounts[0].Transactions {
			if tx.Pending {
				if tx.Posted != 0 || tx.Transacted <= 0 {
					t.Fatalf("hold %s: posted %d, transacted_at %d", tx.ID, tx.Posted, tx.Transacted)
				}
				pending = append(pending, tx.ID)
			} else {
				booked = append(booked, tx.ID)
			}
		}
		return
	}

	now = func() time.Time { return morning }
	if pending, _ := holds(query); len(pending) != 0 {
		t.Fatalf("holds without pending=1: %v", pending)
	}
	pending, booked := holds(query + "&pending=1")
	if len(pending) != 1 || pending[0] != "checking-20260302" {
		t.Fatalf("morning holds = %v", pending)
	}
	for _, id := range booked {
		if id == pending[0] {
			t.Fatalf("%s is both a hold and booked", id)
		}
	}

	now = func() time.Time { return morning.Add(4 * time.Hour) }
	pending, booked = holds(query + "&pending=1")
	if len(pending) != 0 {
		t.Fatalf("holds after noon: %v", pending)
	}
	settled := false
	for _, id := range booked {
		settled = settled || id == "checking-20260302"
	}
	if !settled {
		t.Fatal("the hold did not settle under the same id")
	}
}
