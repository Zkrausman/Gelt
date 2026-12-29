package server

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"math/big"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"gelt/internal/buildinfo"
)

// CobaltFiles contains only operator-selected paths, captured at startup.
type CobaltFiles struct {
	Fleet, Lifecycle, Funnel, Audit, Observer, Benchmark, Diagnostics string
}

type console struct {
	files          CobaltFiles
	etfPath        string
	lowVolPath     string
	benchPath      string
	boardPath      string
	auditPath      string
	driftPath      string
	fixedPath      string
	invVolPath     string
	options        optionsClock
	slots          chan struct{}
	mu             sync.Mutex
	checked        time.Time
	hash           string
	peak           *big.Rat
	first, last    time.Time
	observedBreach string
}

// NewCobaltConsole deliberately has a separate mux from the telemetry server.
// No account, control, theme, static file or authentication routes are mounted.
func NewCobaltConsole(paths CobaltFiles) http.Handler {
	// Capture independent opt-ins once for both requests and event refreshes.
	return &console{
		files: paths, slots: make(chan struct{}, 16),
		fixedPath:  os.Getenv("GELT_COBALT_BARBELL_FORWARD"),
		invVolPath: os.Getenv("GELT_COBALT_BARBELL_INVVOL"),
		driftPath:  os.Getenv("GELT_COBALT_DRIFT_REPORT"),
		auditPath:  os.Getenv("GELT_COBALT_OPTIONS_AUDIT"),
		boardPath:  os.Getenv("GELT_COBALT_LEADERBOARD"),
		benchPath:  os.Getenv("GELT_COBALT_BENCH_SUMMARY"),
		etfPath:    os.Getenv("GELT_COBALT_ETF_FORWARD"),
		lowVolPath: os.Getenv("GELT_COBALT_ETF_LOWVOL"),
		options:    optionsClock{path: os.Getenv("GELT_COBALT_OPTIONS_DIR")},
	}
}

// The v2 console has no public asset routes. Inline only the ops sections of
// the embedded terminal assets inside the existing nonce-bound tags.
var cobaltOps = func() *template.Template {
	page := template.Must(cobaltPage.Clone())
	for _, ext := range []string{"css", "js"} {
		raw, err := webFS.ReadFile("web/cobalt/terminal." + ext)
		_, source, ok := strings.Cut(string(raw), "/* Cobalt ops: barbell forward */")
		if err != nil || !ok {
			panic("missing embedded Cobalt forward asset")
		}
		template.Must(page.New("forward." + ext).Parse(source))
	}
	return page
}()

func (c *console) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "Only GET is supported.", http.StatusMethodNotAllowed)
		return
	}
	switch r.URL.Path {
	case "/":
		nonce := rand.Text()
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'nonce-"+nonce+"'; script-src 'nonce-"+nonce+"'; connect-src 'self'; img-src data:; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = cobaltOps.ExecuteTemplate(w, "ops", nonce)
	case "/api/state":
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(c.stateAt(time.Now().UTC()))
	case "/events":
		c.events(w, r)
	default:
		c.strategy(w, r)
	}
}

// A fixed suffix keeps large, append-only audit logs independent of the
// snapshot size limit. Discard a possible partial first record.
func auditTail(path string) []byte {
	const limit = 256 << 10
	info, err := os.Stat(path) // #nosec G703 -- startup flag only
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	f, err := os.Open(path) // #nosec G304 G703 -- startup flag only
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	start := max(0, info.Size()-limit)
	raw, err := io.ReadAll(io.NewSectionReader(f, start, limit))
	if err != nil {
		return nil
	}
	if start > 0 {
		_, raw, _ = bytes.Cut(raw, []byte("\n"))
		if bytes.Count(raw, []byte("\n")) < 25 {
			return nil
		}
	}
	return raw
}

func (c *console) fingerprint() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Since(c.checked) < time.Second {
		return c.hash
	}
	p := c.files
	h := sha256.New()
	for i, path := range []string{p.Fleet, p.Lifecycle, p.Funnel, p.Observer, p.Benchmark, p.Audit} {
		if path == "" {
			continue
		}
		info, err := os.Stat(path) // #nosec G703 -- startup flag only
		if err != nil {
			continue
		}
		var raw []byte
		if i == 5 {
			raw = auditTail(path)
		} else {
			raw, _ = readReport(path, leaderboardLimit)
		}
		_, _ = fmt.Fprintf(h, "%d:%d:%d:%x;", i, info.ModTime().UnixNano(), info.Size(), sha256.Sum256(raw))
	}
	// Refresh even at a clock boundary with unchanged files.
	raw, status := etfPublication(c.etfPath)
	_, _ = fmt.Fprintf(h, "etf:%s:%x:%d", status, sha256.Sum256(raw), time.Now().Unix()/60)
	if c.lowVolPath != "" {
		_, _ = fmt.Fprintf(h, "lowvol:%x", sha256.Sum256(readLowVol(c.lowVolPath)))
	}
	_ = json.NewEncoder(h).Encode(c.options.summary(time.Now().UTC()))
	_ = json.NewEncoder(h).Encode(benchSummary(c.benchPath))
	_ = json.NewEncoder(h).Encode(manifestLeaderboard(c.boardPath))
	_ = json.NewEncoder(h).Encode(optionsAudit(c.auditPath))
	_ = json.NewEncoder(h).Encode(venueDrift(c.driftPath))
	forward, summaries := c.forwardSnapshot(time.Now().UTC())
	_ = json.NewEncoder(h).Encode(forward)
	_ = json.NewEncoder(h).Encode(summaries)
	c.hash = hex.EncodeToString(h.Sum(nil))
	c.checked = time.Now()
	return c.hash
}

func (c *console) events(w http.ResponseWriter, r *http.Request) {
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	default:
		http.Error(w, "Stream limit reached.", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	ctl := http.NewResponseController(w)
	last := ""
	for {
		hash := c.fingerprint()
		if last != hash {
			_ = ctl.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if _, err := fmt.Fprintf(w, "event: state_updated\ndata: %s\n\n", hash); err != nil || ctl.Flush() != nil {
				return
			}
			_ = ctl.SetWriteDeadline(time.Time{})
			last = hash
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

type consoleState struct {
	BuildVersion string             `json:"build_version"`
	GitCommit    string             `json:"git_commit"`
	VenueDrift   venueDriftView     `json:"venue_drift"`
	Audit        optionsAuditView   `json:"options_audit"`
	Episodes     forwardSummaries   `json:"forward_episodes"`
	Leaderboard  manifestBoard      `json:"leaderboard"`
	Forward      barbellForwardView `json:"barbell_forward"`
	LowVol       lowVolView         `json:"etf_lowvol"`
	Bench        benchView          `json:"bench"`
	Options      optionsView        `json:"options"`
	Barbell      barbellView        `json:"barbell500"`
	Fleet        []fleetCard
	Lifecycle    *allocationView
	Funnel       *funnelView
	Alerts       []alertView
	Observer     *observerSnapshot
	History      []historyView
	Correlations [][]string
}

func snapshot[T any](path string, decode func([]byte) *T) *T {
	raw, _ := readReport(path, leaderboardLimit)
	if len(raw) == 0 || !utf8.Valid(raw) {
		return nil
	}
	return decode(raw)
}

func (c *console) stateAt(now time.Time) consoleState {
	p := c.files
	s := consoleState{BuildVersion: buildinfo.Version, GitCommit: buildinfo.Commit}
	s.Options = c.options.summary(now)
	s.Bench = benchSummary(c.benchPath)
	s.Leaderboard = manifestLeaderboard(c.boardPath)
	s.Audit = optionsAudit(c.auditPath)
	s.VenueDrift = venueDrift(c.driftPath)
	s.Forward, s.Episodes = c.forwardSnapshot(now)
	raw, status := readReport(p.Fleet, leaderboardLimit)
	if rows := decodeFleet(raw); rows != nil && utf8.Valid(raw) {
		s.Fleet = *rows
	}
	before := c.primaryIdentity()
	s.Barbell = c.barbell(raw, s.Fleet, now)
	s.LowVol = c.lowVolSummary(before, s.Barbell, now)
	if status != http.StatusOK {
		s.Barbell.CryptoStatus = "invalid"
	}
	s.Lifecycle = snapshot(p.Lifecycle, decodeAllocation)
	s.Funnel = snapshot(p.Funnel, decodeFunnel)
	s.Alerts = decodeAlerts(auditTail(p.Audit))
	s.Observer = snapshot(p.Observer, func(raw []byte) *observerSnapshot {
		var o observerSnapshot
		if !decodeObserver(raw, &o) {
			return nil
		}
		return &o
	})
	if b, _ := readLeaderboard(p.Benchmark); b != nil {
		s.History, s.Correlations = historical(b)
	}
	return s
}
