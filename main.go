// Command bridge-example serves one bank feed to Econumo over the SimpleFIN
// protocol: a claim that trades BRIDGE_TOKEN for an access URL, and an
// accounts endpoint behind that URL's Basic credentials.
package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const accessUser = "bridge"

// Econumo asks for at most 400 days at a time; the cap only stops a request
// that would make the connector page through years of history.
const maxRangeDays = 500

type settings struct{ token, port string }

// The token is one path segment Econumo escapes before sending; with only
// unreserved characters the escaping is a no-op, so the decoded segment can
// be compared as is.
var tokenRule = regexp.MustCompile(`^[A-Za-z0-9._~-]{32,}$`)

func loadSettings(getenv func(string) string) (settings, error) {
	s := settings{token: getenv("BRIDGE_TOKEN"), port: getenv("PORT")}
	if !tokenRule.MatchString(s.token) {
		return settings{}, errors.New("BRIDGE_TOKEN must be at least 32 characters from A-Z a-z 0-9 . _ ~ - (try: openssl rand -hex 32)")
	}
	if s.port == "" {
		s.port = "8192"
	}
	return s, nil
}

// accessPassword is derived from the token rather than stored, so the bridge
// keeps no state and the claim can be repeated; it is not the token itself,
// so the access URL Econumo keeps cannot be used to claim again.
func accessPassword(token string) string {
	mac := hmac.New(sha256.New, []byte(token))
	mac.Write([]byte("bridge-access-v1"))
	return hex.EncodeToString(mac.Sum(nil))
}

// equal hashes both sides first so the comparison takes the same time
// whatever the lengths.
func equal(a, b string) bool {
	ha, hb := sha256.Sum256([]byte(a)), sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(ha[:], hb[:]) == 1
}

func newHandler(token string) http.Handler {
	password := accessPassword(token)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /claim/{token}", func(w http.ResponseWriter, r *http.Request) {
		if !equal(r.PathValue("token"), token) {
			fail(w, http.StatusForbidden, "forbidden")
			return
		}
		scheme := "http"
		// A chain of proxies sends a list; the first value is the client's.
		proto, _, _ := strings.Cut(r.Header.Get("X-Forwarded-Proto"), ",")
		if r.TLS != nil || strings.EqualFold(strings.TrimSpace(proto), "https") {
			scheme = "https"
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(scheme + "://" + accessUser + ":" + password + "@" + r.Host))
	})
	mux.HandleFunc("GET /accounts", func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || !(equal(user, accessUser) && equal(pass, password)) {
			fail(w, http.StatusForbidden, "forbidden")
			return
		}
		serveAccounts(w, r)
	})
	return mux
}

type wireTransaction struct {
	ID          string `json:"id"`
	Posted      int64  `json:"posted"`
	Transacted  int64  `json:"transacted_at,omitempty"`
	Amount      string `json:"amount"`
	Description string `json:"description"`
	Payee       string `json:"payee"`
	Pending     bool   `json:"pending"`
}

type wireAccount struct {
	Org struct {
		Name string `json:"name"`
	} `json:"org"`
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Currency     string            `json:"currency"`
	Balance      string            `json:"balance"`
	Transactions []wireTransaction `json:"transactions"`
}

type wireDocument struct {
	Errors   []string      `json:"errors"`
	Accounts []wireAccount `json:"accounts"`
}

func serveAccounts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	balancesOnly := q.Get("balances-only") == "1"
	var from, to time.Time
	if !balancesOnly {
		start, err1 := strconv.ParseInt(q.Get("start-date"), 10, 64)
		end, err2 := strconv.ParseInt(q.Get("end-date"), 10, 64)
		// start >= 0 keeps end-start from overflowing.
		if err1 != nil || err2 != nil || start < 0 || end < start || end-start > maxRangeDays*24*60*60 {
			fail(w, http.StatusBadRequest, "bad request")
			return
		}
		from, to = time.Unix(start, 0), time.Unix(end, 0)
	}

	accounts, err := ListAccounts(r.Context())
	if err != nil {
		connectorFailed(w, err)
		return
	}
	doc := wireDocument{Errors: []string{}, Accounts: []wireAccount{}}
	for _, a := range accounts {
		wa := wireAccount{ID: a.ID, Name: a.Name, Currency: a.Currency, Balance: a.Balance, Transactions: []wireTransaction{}}
		wa.Org.Name = a.Org
		if !balancesOnly {
			rows, err := ListTransactions(r.Context(), a.ID, from, to)
			if err != nil {
				connectorFailed(w, err)
				return
			}
			for _, t := range rows {
				wa.Transactions = append(wa.Transactions, wireTransaction{
					ID: t.ID, Posted: t.Posted.Unix(), Amount: t.Amount, Description: t.Description, Payee: t.Payee,
				})
			}
			// Holds are sent only when asked for, and are not cut to the
			// range: they are what the bank shows now.
			if q.Get("pending") == "1" {
				holds, err := ListPending(r.Context(), a.ID)
				if err != nil {
					connectorFailed(w, err)
					return
				}
				for _, t := range holds {
					wa.Transactions = append(wa.Transactions, wireTransaction{
						ID: t.ID, Transacted: t.Posted.Unix(), Amount: t.Amount, Description: t.Description, Payee: t.Payee, Pending: true,
					})
				}
			}
		}
		doc.Accounts = append(doc.Accounts, wa)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(doc)
}

// Econumo shows any non-2xx other than 401/403 as "temporarily unavailable"
// and retries later; the connector's error stays in this process's log.
func connectorFailed(w http.ResponseWriter, err error) {
	log.Printf("connector error: %v", err)
	fail(w, http.StatusBadGateway, "bad gateway")
}

// fail writes a fixed text: nothing from the request or the token ever
// reaches an error body.
func fail(w http.ResponseWriter, status int, text string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(text))
}

func main() {
	s, err := loadSettings(os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	srv := &http.Server{
		Addr:              ":" + s.port,
		Handler:           newHandler(s.token),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("bridge listening on :%s", s.port)
	log.Fatal(srv.ListenAndServe())
}
