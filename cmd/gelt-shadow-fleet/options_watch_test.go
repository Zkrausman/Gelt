//go:build linux

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func watchTestRoot(t *testing.T, parent string) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(parent)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	return root
}

func syncFlags(dir, observed, watch string) []string {
	args := replayFlags(dir)
	args[1] = optionsWatchOp
	return append(args, "-observed-at-file", observed, "-watch-out", watch)
}

func TestSyncOptionsWatchCLI(t *testing.T) {
	dir := privateReplayDir(t)
	name := filepath.Base(writeReplayDay(t, dir, 15, "19:44:00"))
	sidecar := observationFile(t, name+"=2025-02-06T19:45:00Z\n")
	path := filepath.Join(privateReplayDir(t), "watch")
	args := syncFlags(dir, sidecar, path)
	raw := runOperatorCLI(t, 0, args...)
	var got watchReceipt
	if err := json.Unmarshal(raw, &got); err != nil || got.Count != 2 || got.Status != "NOT_QUALIFIED" ||
		got.Feed != "indicative" || !got.Tier3Locked || got.Route != "ROUTE_SHADOW_ONLY" ||
		got.OptionsLiveUnlockUSD != "2500.00" || len(got.Marks) != 1 || got.Marks[0].Book.Remaining != 1 {
		t.Fatal(string(raw), err)
	}
	canonical, err := json.Marshal(got)
	if err != nil || !bytes.Equal(append(canonical, '\n'), raw) {
		t.Fatal("noncanonical stdout", err)
	}
	old, err := os.Lstat(path)
	if err != nil || old.Mode() != 0600 {
		t.Fatal("watch mode", err)
	}
	var out bytes.Buffer
	again := append(args[2:], "--op="+optionsWatchOp)
	if !optionsReplayRequested(again) || replayOptionsSnapshots(again, &out) != nil || !bytes.Equal(out.Bytes(), raw) {
		t.Fatal("inline dispatch or deterministic repeat")
	}
	info, err := os.Lstat(path)
	if err != nil || os.SameFile(old, info) || info.Mode() != 0600 {
		t.Fatal("not replaced atomically", err)
	}
	expected := "SPY250221C00100000\nSPY250221C00105000\n"
	root := watchTestRoot(t, filepath.Dir(path))
	checkFile := func() {
		data, err := root.ReadFile("watch")
		if err != nil || string(data) != expected {
			t.Fatal("changed watch", string(data), err)
		}
		if files, err := os.ReadDir(filepath.Dir(path)); err != nil || len(files) != 1 {
			t.Fatal(files, err)
		}
	}
	checkFile()
	// A short prefix is permitted only by the forward operation.
	refuseOptionsReplay(t, append(replayFlags(dir), "-observed-at-file", sidecar)...)
	for _, suffix := range [][]string{{"-mode", "live-forward"}, {"-op", "collect-options"}, {"-watch-file", path},
		{"-env-file", "forbidden"}, {"-watch-out", path}, {"--json"}, {"-op", optionsReplayOp}, {"extra"}} {
		refuseOptionsReplay(t, append(args, suffix...)...)
	}
	refuseOptionsReplay(t, args[:len(args)-2]...)
	refuseOptionsReplay(t, append(args[:len(args)-4:len(args)-4], "-watch-out", path)...)
	refuseOptionsReplay(t, append(replayFlags(dir), "-watch-out", path)...)
	if raw := runOperatorCLI(t, 1, append(args, "-op", "collect-options")...); len(raw) != 0 {
		t.Fatal(string(raw))
	}
	// A bad or incomplete next observation must leave both prior legs intact.
	writeReplayDay(t, dir, 13, "19:44:00")
	refuseOptionsReplay(t, args...)
	checkFile()
}

func TestSyncOptionsWatchRefusesUnsafeDestination(t *testing.T) {
	dir := privateReplayDir(t)
	snapshot := writeReplayDay(t, dir, 15, "19:44:00")
	sidecar := observationFile(t, filepath.Base(snapshot)+"=2025-02-06T19:45:00Z")
	private := privateReplayDir(t)
	path := filepath.Join(private, "watch")
	target := filepath.Join(private, "target")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	root := watchTestRoot(t, private)
	must(os.WriteFile(target, []byte("SPY250221C00105000\n"), 0600))
	refuse := func(dest string) { t.Helper(); refuseOptionsReplay(t, syncFlags(dir, sidecar, dest)...) }
	for _, dest := range []string{"relative", private + "/./watch", sidecar, snapshot, filepath.Join(dir, "watch"),
		filepath.Join(private, "HEAD"), filepath.Join(private, ".git"), filepath.Join(private, ".env")} {
		refuse(dest)
	}
	must(os.Symlink(target, path))
	refuse(path)
	must(os.Remove(path))
	must(os.Link(target, path))
	refuse(path)
	must(os.Remove(path))
	alias := filepath.Join(privateReplayDir(t), "alias")
	must(os.Symlink(private, alias))
	refuse(filepath.Join(alias, "watch"))
	for _, body := range []string{"", "  ", "invalid file", "SPY260230C00100000\n", strings.Repeat(" ", watchLimit+1)} {
		must(os.WriteFile(path, []byte(body), 0600))
		refuse(path)
		if b, err := root.ReadFile("watch"); err != nil || string(b) != body {
			t.Fatal("clobbered existing data", err)
		}
	}
	must(os.WriteFile(path, []byte("\n"), 0600))
	must(os.Chmod(path, 0644)) // #nosec G302 -- deliberate synthetic refusal
	refuse(path)
	must(os.Chmod(path, 0600))
	locked, err := root.Open(".")
	must(err)
	must(syscall.Flock(int(locked.Fd()), syscall.LOCK_EX|syscall.LOCK_NB))
	refuse(path)
	must(locked.Close())
	must(os.WriteFile(filepath.Join(private, ".git"), []byte("gitdir: synthetic"), 0600))
	refuse(path)
	if data, err := root.ReadFile("target"); err != nil || string(data) != "SPY250221C00105000\n" {
		t.Fatal(err)
	}
}

// TestForwardWatchDriver is invoked by shadow_e2e. Every request terminates
// in memory. There is no socket, external endpoint or caller environment.
func TestForwardWatchDriver(t *testing.T) {
	const long, short = "SPY261218C00100000", "SPY261218C00105000"
	dir, inputs := privateReplayDir(t), privateReplayDir(t)
	watch := filepath.Join(inputs, "watch")
	sidecar := filepath.Join(inputs, "observed")
	fixture := filepath.Join(inputs, "fixture")
	if err := os.WriteFile(fixture, []byte("APCA_API_KEY_ID="+fixtureID+"\nAPCA_API_SECRET_KEY="+fixtureSecret+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var observations strings.Builder
	var final []byte
	for _, day := range []int{3, 4, 7, 8, 9, 10, 11, 14, 15, 16} {
		at := time.Date(2026, 12, day, 19, 45, 0, 0, time.UTC)
		stamp := at.Add(-time.Minute).Format(time.RFC3339)
		quote := func(symbol, bid, ask string) string {
			return fmt.Sprintf(`%q:{"latestQuote":{"bp":%s,"ap":%s,"t":%q}}`, symbol, bid, ask, stamp)
		}
		bid, ask := "3", "3.474"
		switch day {
		case 10:
			bid, ask = "3.5", "4"
		case 16:
			bid, ask = "4", "4.5"
		}
		pair := quote(long, bid, ask) + "," + quote(short, "1", "1.1")
		batches := 0
		tr := collectTransport(func(r *http.Request) (*http.Response, error) {
			q := r.URL.Query()
			root := q.Get("root_symbol")
			if r.Method != http.MethodGet || q.Get("feed") != "indicative" {
				t.Fatal("unexpected capture")
			}
			rows := quote(root+"270108C00100000", "2", "2.1")
			if root == "" {
				batches++
				if day <= 4 || q.Get("symbols") != long+","+short {
					t.Fatal("wrong watch batch", day)
				}
				rows = pair
			} else if root == "SPY" && day <= 4 {
				rows = pair
			}
			body := `{"snapshots":{` + rows + `},"next_page_token":null}`
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		source := watch
		if day == 3 {
			source = ""
		}
		var capture bytes.Buffer
		if err := collectWatchedOptions(t.Context(), dir, fixture, source, &capture, tr, at); err != nil {
			t.Fatal(day, err)
		}
		var receipt struct {
			Digest string `json:"sha256"`
		}
		if err := json.Unmarshal(capture.Bytes(), &receipt); err != nil || day > 4 && batches != 1 || day <= 4 && batches != 0 {
			t.Fatal(day, batches, err)
		}
		fmt.Fprintf(&observations, "%s.json=%s\n", receipt.Digest, at.Format(time.RFC3339))
		if err := os.WriteFile(sidecar, []byte(observations.String()), 0600); err != nil {
			t.Fatal(err)
		}
		args := syncFlags(dir, sidecar, watch)
		if day == 3 {
			final = runOperatorCLI(t, 0, args...)
		} else {
			var out bytes.Buffer
			if err := syncOptionsWatch(args, &out); err != nil {
				t.Fatal(day, err)
			}
			final = out.Bytes()
		}
		count, expected := 2, long+"\n"+short+"\n"
		if day == 16 {
			count, expected = 0, "\n"
		}
		var report watchReceipt
		if err := json.Unmarshal(final, &report); err != nil || report.Count != count {
			t.Fatal(day, err, string(final))
		}
		if info, err := os.Lstat(watch); err != nil || info.Mode() != 0600 {
			t.Fatal(day, err)
		}
		if data, err := watchTestRoot(t, inputs).ReadFile("watch"); err != nil || string(data) != expected {
			t.Fatal(day, string(data), err)
		}
		if got, err := optionWatch(watch, at.AddDate(0, 0, 1)); err != nil || len(got) != count {
			t.Fatal("collector round trip", day, got, err)
		}
	}
	fmt.Printf("forward-watch %s", final)
}

// Model updated_since as trade OR quote recency. A qualifying trade does
// not refresh either side of the vertical. No actual filter request is sent.
func TestForwardWatchUpdatedSinceIsNotQuoteFreshness(t *testing.T) {
	at := time.Date(2025, 2, 7, 19, 45, 0, 0, time.UTC)
	since := at.Add(-15 * time.Minute)
	stale := at.Add(-50 * time.Minute)
	recent := func(trade, quote time.Time) bool { return trade.After(since) || quote.After(since) }
	if !recent(at, stale) || !recent(stale, at) || recent(stale, stale) {
		t.Fatal("invalid updated_since fixture")
	}
	const long, short = "SPY250221C00100000", "SPY250221C00105000"
	for _, bad := range []string{"", long, short} {
		for _, missing := range []bool{false, true} {
			if bad == "" && missing {
				continue
			}
			t.Run(fmt.Sprintf("%s/missing=%t", bad, missing), func(t *testing.T) {
				dir, inputs := privateReplayDir(t), privateReplayDir(t)
				first := filepath.Base(writeReplayDay(t, dir, 15, "19:44:00")) + "=2025-02-06T19:45:00Z\n"
				sidecar := observationFile(t, first)
				watch := filepath.Join(inputs, "watch")
				args := syncFlags(dir, sidecar, watch)
				if err := syncOptionsWatch(args, io.Discard); err != nil {
					t.Fatal(err)
				}
				fixture := filepath.Join(inputs, "fixture")
				if err := os.WriteFile(fixture, []byte("APCA_API_KEY_ID="+fixtureID+"\nAPCA_API_SECRET_KEY="+fixtureSecret+"\n"), 0600); err != nil {
					t.Fatal(err)
				}
				// Discovery returns different strikes. Both held legs must be
				// obtained through the watch batch even on this 14 DTE date.
				row := func(symbol string) string {
					quoteAt := at
					if symbol == bad {
						quoteAt = stale
						if missing {
							quoteAt = time.Time{}
						}
					}
					if !recent(at, quoteAt) {
						t.Fatal("row would be filtered out")
					}
					trade := fmt.Sprintf(`"latestTrade":{"t":%q}`, at.Format(time.RFC3339))
					if quoteAt.IsZero() {
						return fmt.Sprintf(`%q:{%s}`, symbol, trade)
					}
					bid, ask := "3", "3.1"
					if symbol == short {
						bid, ask = "1", "1.1"
					}
					return fmt.Sprintf(`%q:{%s,"latestQuote":{"bp":%s,"ap":%s,"t":%q}}`, symbol, trade, bid, ask, quoteAt.Format(time.RFC3339))
				}
				tr := collectTransport(func(r *http.Request) (*http.Response, error) {
					q := r.URL.Query()
					root := q.Get("root_symbol")
					rows := row(root + "250307C00100000")
					if root == "" {
						if q.Get("symbols") != long+","+short {
							t.Fatal("unexpected watched symbols")
						}
						rows = row(long) + "," + row(short)
					}
					body := `{"snapshots":{` + rows + `},"next_page_token":null}`
					return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
				})
				var out bytes.Buffer
				if err := collectWatchedOptions(t.Context(), dir, fixture, watch, &out, tr, at); err != nil {
					t.Fatal(err)
				}
				var capture struct {
					Digest string `json:"sha256"`
				}
				if err := json.Unmarshal(out.Bytes(), &capture); err != nil {
					t.Fatal(err)
				}
				body := first + capture.Digest + ".json=" + at.Format(time.RFC3339) + "\n"
				if err := os.WriteFile(sidecar, []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
				out.Reset()
				err := syncOptionsWatch(args, &out)
				if bad == "" {
					var got watchReceipt
					if err != nil || json.Unmarshal(out.Bytes(), &got) != nil || got.Count != 2 || len(got.Marks) != 2 {
						t.Fatal("fresh control was not marked", err)
					}
				} else if err == nil || out.Len() != 0 {
					t.Fatal("inferred a mark or fill", out.String())
				}
				if data, err := watchTestRoot(t, inputs).ReadFile("watch"); err != nil || string(data) != long+"\n"+short+"\n" {
					t.Fatal("lost outstanding watch", err)
				}
			})
		}
	}
}

func TestWatchSpreadFlags(t *testing.T) {
	dir := privateReplayDir(t)
	name := filepath.Base(writeReplayDay(t, dir, 15, "19:44:00"))
	sidecar := observationFile(t, name+"=2025-02-06T19:45:00Z\n")
	watch := filepath.Join(privateReplayDir(t), "watch")
	args := syncFlags(dir, sidecar, watch)
	for _, fields := range [][]string{
		{"-max-spread-pct"}, {"-max-spread-pct="}, {"-max-spread-pct", "NaN"},
		{"--max-spread-pct=-1"}, {"-max-spread-pct", "0"}, {"-max-spread-pct", "100.0000000000000001"},
		{"-max-spread-pct", "25%"}, {"-max-spread-pct", "1/4"}, {"-max-spread-pct", "1e1"},
		{"--max-spread-pct=25", "-max-spread-pct", "25"}, {"-max-spread-pct", "-op", optionsWatchOp},
	} {
		refuseOptionsReplay(t, append(args, fields...)...)
	}
	// Do not remove an option that appears in a missing value's slot.
	bad := append([]string{"-cash", "-max-spread-pct", "25", "250"}, args[:8]...)
	refuseOptionsReplay(t, append(bad, args[10:]...)...)
	refuseOptionsReplay(t, append(replayFlags(dir), "-max-spread-pct", "25")...)
	if _, err := os.Lstat(watch); !os.IsNotExist(err) {
		t.Fatal("invalid flags published a watch", err)
	}
	var out bytes.Buffer
	var got watchReceipt
	if err := syncOptionsWatch(append(args, "--max-spread-pct=13.5"), &out); err != nil ||
		json.Unmarshal(out.Bytes(), &got) != nil || got.Count != 0 || len(got.Marks) != 0 ||
		len(got.Rejections) != 1 || got.Rejections[0].Reason != "relative_spread" {
		t.Fatal(got, err)
	}
	if data, err := os.ReadFile(filepath.Clean(watch)); err != nil || string(data) != "\n" {
		t.Fatal("no-entry result must publish one LF", err)
	}
	out.Reset()
	if err := syncOptionsWatch(append([]string{"-max-spread-pct", "13.7"}, args...), &out); err != nil {
		t.Fatal(err)
	}
	want := "SPY250221C00100000\nSPY250221C00105000\n"
	refuseOptionsReplay(t, append(args, "-max-spread-pct=13.5")...)
	if data, err := os.ReadFile(filepath.Clean(watch)); err != nil || string(data) != want {
		t.Fatal("threshold change dropped held legs", err)
	}
}

func TestWatchRejectsDifferentActivePair(t *testing.T) {
	dir := privateReplayDir(t)
	name := filepath.Base(writeReplayDay(t, dir, 15, "19:44:00"))
	sidecar := observationFile(t, name+"=2025-02-06T19:45:00Z\n")
	watch := filepath.Join(privateReplayDir(t), "watch")
	previous := []byte("SPY250221C00100000\nSPY250221C00110000\n")
	if err := os.WriteFile(watch, previous, 0600); err != nil {
		t.Fatal(err)
	}
	refuseOptionsReplay(t, syncFlags(dir, sidecar, watch)...)
	if data, err := os.ReadFile(filepath.Clean(watch)); err != nil || !bytes.Equal(data, previous) {
		t.Fatal("changed active pair", err)
	}
}
