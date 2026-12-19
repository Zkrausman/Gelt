//go:build gelt_btc_paper

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

const manualHost = "127.0.0.1:8770"

//go:embed manual.html
var manualHTML string

// A redirected owner file only. Never source a shell, inherit keys from
// the environment or accept configuration in a browser request.
func manualAPI(f *os.File) (paperAPI, error) {
	var st unix.Stat_t
	if unix.Fstat(int(f.Fd()), &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Mode&0777 != 0600 || int(st.Uid) != os.Getuid() {
		return paperAPI{}, errHold
	}
	raw, err := io.ReadAll(io.LimitReader(f, 2049))
	defer clear(raw)
	if err != nil || len(raw) > 2048 {
		return paperAPI{}, errHold
	}
	fields := map[string]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || (k != "APCA_API_KEY_ID" && k != "APCA_API_SECRET_KEY") || fields[k] != "" {
			return paperAPI{}, errHold
		}
		if len(v) >= 2 && (v[0] == '"' || v[0] == 39) && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		}
		if !validAuth(v) {
			return paperAPI{}, errHold
		}
		fields[k] = v
	}
	if len(fields) != 2 {
		return paperAPI{}, errHold
	}
	return paperAPI{fields["APCA_API_KEY_ID"], fields["APCA_API_SECRET_KEY"], fixedTransport()}, nil
}

func serveManual() error {
	if os.Getuid() == 0 || os.Getuid() != os.Geteuid() || os.Getenv("SSL_CERT_FILE") != "" || os.Getenv("SSL_CERT_DIR") != "" {
		return errHold
	}
	api, err := manualAPI(os.Stdin)
	_ = os.Stdin.Close()
	if err != nil {
		return errHold
	}
	owner, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil || !filepath.IsAbs(owner.HomeDir) {
		return errHold
	}
	s, err := openPrivateDir(filepath.Join(owner.HomeDir, ".gelt-manual-btc"))
	if err != nil {
		return errHold
	}
	defer func() { _ = s.dir.Close() }()
	if unix.Flock(int(s.dir.Fd()), unix.LOCK_EX|unix.LOCK_NB) != nil {
		return errHold
	}
	l, err := net.Listen("tcp4", manualHost)
	if err != nil {
		return errHold
	}
	srv := http.Server{Handler: newManual(api, s), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 35 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192}
	return srv.Serve(l)
}

type manual struct {
	mu                   sync.Mutex
	api                  paperAPI
	state                store
	host, csrf, nonce    string
	last                 time.Time
	status, filled, side string
}

func newManual(api paperAPI, s store) *manual {
	return &manual{api: api, state: s, host: manualHost, csrf: rand.Text(), nonce: rand.Text(), status: "Ready"}
}

type manualView struct {
	Held, Available, Quantity, Status, Filled, Side, Nonce string
	CanSell, CanBuy, Pending                               bool
}

func (m *manual) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'nonce-"+m.csrf+"'; style-src 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	deny := func() { http.Error(w, "Unavailable", http.StatusForbidden) }
	if r.Host != m.host || r.URL.RawQuery != "" || r.ContentLength != 0 || r.URL.IsAbs() {
		deny()
		return
	}
	if r.Method == "GET" && r.URL.Path == "/" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, strings.ReplaceAll(manualHTML, "__TOKEN__", m.csrf))
		return
	}
	if r.Header.Get("X-Gelt-Token") != m.csrf {
		deny()
		return
	}
	action := strings.TrimPrefix(r.URL.Path, "/")
	if action == "state" && r.Method == "GET" {
		action = ""
	} else if (action != "buy" && action != "sell") || r.Method != "POST" || len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != "http://"+m.host {
		deny()
		return
	}
	if !m.mu.TryLock() {
		http.Error(w, "Busy", http.StatusConflict)
		return
	}
	defer m.mu.Unlock()
	if action != "" {
		if r.Header.Get("X-Gelt-Click") != m.nonce || time.Since(m.last) < time.Second {
			deny()
			return
		}
		m.nonce = rand.Text()
		m.last = time.Now()
	}
	ctx, cancel := context.WithTimeout(r.Context(), 28*time.Second)
	defer cancel()
	view := m.update(ctx, action)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(view)
}

// Round values down for display so a sub-dollar holding never looks eligible.
func dollars(n *big.Rat) string {
	cents := new(big.Int).Mul(n.Num(), big.NewInt(100))
	cents.Quo(cents, n.Denom())
	s := cents.String()
	for len(s) < 3 {
		s = "0" + s
	}
	return s[:len(s)-2] + "." + s[len(s)-2:]
}

func (m *manual) position(ctx context.Context) (manualView, error) {
	v := manualView{Held: "0.00", Available: "0.00", Quantity: "0"}
	rows, err := m.api.list(ctx, "positions", nil)
	if err != nil {
		return manualView{}, errHold
	}
	found := false
	for _, raw := range rows {
		f := selectFields(raw, "symbol", "qty", "qty_available", "current_price", "side")
		if f.str("symbol") == "" {
			return manualView{}, errHold
		}
		if !btc(f.str("symbol")) {
			continue
		}
		q, a, p := num(f.str("qty")), num(f.str("qty_available")), num(f.str("current_price"))
		if found || q == nil || q.Sign() < 0 || p == nil || p.Sign() <= 0 || f.str("side") != "long" {
			return manualView{}, errHold
		}
		found = true
		v.Quantity = f.str("qty")
		v.Held = dollars(new(big.Rat).Mul(q, p))
		if a == nil || a.Sign() < 0 || a.Cmp(q) > 0 {
			v.Available = ""
			continue
		}
		value := new(big.Rat).Mul(a, p)
		v.Available = dollars(value)
		v.CanSell = value.Cmp(big.NewRat(1, 1)) >= 0
	}
	return v, nil
}

type manualOrder struct {
	Symbol   string `json:"symbol"`
	Side     string `json:"side"`
	Notional string `json:"notional"`
	Type     string `json:"type"`
	TIF      string `json:"time_in_force"`
	Client   string `json:"client_order_id"`
}

func dollarOrder(side, id string) manualOrder {
	return manualOrder{"BTC/USD", side, "1.00", "market", "ioc", id}
}

func (m *manual) update(ctx context.Context, action string) manualView {
	pending := !m.state.absent("pending")
	if pending {
		// A pending click can only inspect its original order, even on restart.
		m.nonce = rand.Text()
		m.order(ctx, "")
	} else if action != "" {
		m.side, m.filled, m.status = action, "", "Position unavailable"
		before, err := m.position(ctx)
		if err == nil {
			if action == "sell" && !before.CanSell {
				m.status = "Need $1 available"
			} else {
				m.order(ctx, action)
			}
		}
	}
	v, err := m.position(ctx)
	v.Status, v.Filled, v.Side, v.Nonce = m.status, m.filled, m.side, m.nonce
	v.Pending = !m.state.absent("pending")
	v.CanBuy = err == nil && !v.Pending
	v.CanSell = v.CanSell && v.CanBuy
	return v
}

func (m *manual) order(ctx context.Context, side string) {
	m.status = "Unconfirmed"
	var q manualOrder
	var raw []byte
	var err error
	if side != "" {
		q = dollarOrder(side, "manual-"+rand.Text())
		body, _ := json.Marshal(q)
		if ctx.Err() != nil || m.state.once("pending", body) != nil {
			return
		}
		raw, err = m.api.request(ctx, http.MethodPost, "orders", nil, body)
		if e, ok := err.(postStatus); ok && (e.status == 422 || e.status == 403) {
			// A status alone cannot distinguish a duplicate from non-creation.
			m.status = "Unconfirmed · HTTP " + strconv.Itoa(e.status)
			return
		}
	} else {
		b := m.state.read("pending")
		if json.Unmarshal(b, &q) != nil || q != dollarOrder(q.Side, q.Client) || (q.Side != "buy" && q.Side != "sell") || len(q.Client) != 33 || !strings.HasPrefix(q.Client, "manual-") || strings.ContainsAny(q.Client, "/\\") {
			return
		}
		canonical, _ := json.Marshal(q)
		if !bytes.Equal(canonical, b) {
			return
		}
		m.side = q.Side
		raw, err = m.api.request(ctx, http.MethodGet, "orders:by_client_order_id", url.Values{"client_order_id": {q.Client}}, nil)
	}
	if err != nil {
		return
	}
	f := selectFields(raw, "client_order_id", "symbol", "side", "type", "time_in_force", "status", "filled_qty", "notional")
	filled := num(f.str("filled_qty"))
	if f.str("client_order_id") != q.Client || !btc(f.str("symbol")) || f.str("side") != q.Side || f.str("type") != "market" || f.str("time_in_force") != "ioc" || filled == nil || filled.Sign() < 0 || (f["notional"] != nil && !same(f.str("notional"), num("1"))) {
		return
	}
	m.filled = f.str("filled_qty")
	switch f.str("status") {
	case "accepted", "pending_new", "new":
		m.status = "Accepted"
	case "partially_filled":
		m.status = "Partially filled"
	case "filled":
		if filled.Sign() == 0 {
			return
		}
		m.status = "Filled"
		m.finish(q)
	case "expired", "canceled", "rejected":
		m.status = map[string]string{"expired": "Expired", "canceled": "Canceled", "rejected": "Rejected"}[f.str("status")]
		m.finish(q)
	}
}

func (m *manual) finish(q manualOrder) {
	fd := int(m.state.dir.Fd())
	if unix.Renameat2(fd, "pending", fd, q.Client, unix.RENAME_NOREPLACE) != nil || m.state.dir.Sync() != nil {
		m.status = "Journal unavailable"
	}
}
