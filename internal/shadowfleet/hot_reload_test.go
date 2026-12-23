//go:build linux

package shadowfleet

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gelt/pkg/rules"
)

const hotHourly = `{"schema":"crypto-rules/v5","venue":"alpaca","symbol":"ETH/USD","timeframe":"1h","position":"LONG","cash":"zero","min_hold_hours":0,"cooldown_hours":0,"session_utc_start":0,"session_utc_end":0,"atr_period":0,"atr_trail_mult_bps":0,"signals":[{"kind":"donchian_channel","n":1,"m":1}]}`
const hotRotation = `{"schema":"crypto-rules/v5.1","venue":"alpaca","symbols":["BTC/USD","ETH/USD","SOL/USD","AVAX/USD","LTC/USD","LINK/USD"],"timeframe":"1h","position":"LONG","cash":"zero","feature":"momentum_rotation","window":5,"band_mult_bps":0,"top_k":2,"sizing":"rv20","target_vol_bps":25,"stop":"atr_trail","atr_period":4,"atr_mult_bps":15000}`

func hotManifest(id, packet string) []byte {
	return fmt.Appendf(nil, `{"version":1,"strategy_id":"%s","fee_bps":25,"slippage_bps":5,"starting_cash":"10000","rules":[%s]}`, id, packet)
}

func syncHot(t *testing.T, r *ManifestRegistry, dir string) ReloadResult {
	t.Helper()
	start := time.Now()
	select {
	case result := <-r.SyncManifestDir(t.Context(), dir):
		elapsed := time.Since(start)
		if elapsed >= time.Second {
			t.Fatal(elapsed)
		}
		if len(result.Added) > 0 {
			t.Logf("enrolled %d strategies in %s", len(result.Added), elapsed)
		}
		return result
	case <-time.After(time.Second):
		t.Fatal("scan deadline")
	}
	return ReloadResult{}
}

func TestHotReload(t *testing.T) {
	dir := t.TempDir()
	r, err := NewManifestRegistry()
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "legacy.json"), hotManifest("existing", hotHourly))
	if got := syncHot(t, r, dir); got.Err != nil || !slices.Equal(got.Added, []string{"existing"}) {
		t.Fatal(got)
	}
	original := r.Snapshot()[0]
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	observe := func(i int) SimulatedClose {
		p := fmt.Sprint(100 + i)
		bar := Bar{"ETH/USD", start.Add(time.Duration(i) * time.Hour), p, p, p, p, "1"}
		result, e := original.Observe([]Bar{bar}, bar.T.Add(time.Hour))
		if e != nil {
			t.Fatal(e)
		}
		return result
	}
	observe(0)
	observe(1)
	write(t, filepath.Join(dir, "rotate.json"), hotManifest("rotate", hotRotation))
	write(t, filepath.Join(dir, "daily.json"), []byte(shadowDaily))
	if got := syncHot(t, r, dir); got.Err != nil || !slices.Equal(got.Added, []string{"rotate", "solo"}) {
		t.Fatal(got)
	}
	active := r.Snapshot()
	if len(active) != 3 || active[0] != original || active[2].Interval() != day {
		t.Fatal("active book reset")
	}
	if result := observe(2); !bytes.Contains(result.Event, []byte(`"Side":"buy"`)) {
		t.Fatal("warmup lost")
	}
	rotation := active[1]
	var frames []Bar
	for _, s := range rotation.Symbols() {
		frames = append(frames, Bar{s, start, "100", "100", "100", "100", "1"})
	}
	closeAt := start.Add(time.Hour)
	if _, err = rotation.Observe(frames[:5], closeAt); err == nil {
		t.Fatal("accepted missing asset")
	}
	result, err := rotation.Observe(frames, closeAt)
	if err != nil || len(result.Targets) != 6 || result.Event != nil {
		t.Fatal(result, err)
	}
	rotation.Manifest()[0] = '!'
	rotation.Symbols()[0] = "invalid"
	if !bytes.Equal(rotation.Manifest(), hotManifest("rotate", hotRotation)) || rotation.Symbols()[0] != "AVAX/USD" || len(rotation.Digest()) != 64 {
		t.Fatal("exposed mutable config")
	}
	// Restart the simulated tick loop with the active handles. A rescan
	// cannot re-enroll a strategy or replay a previously consumed bar.
	restored, err := NewManifestRegistry(active...)
	if err != nil {
		t.Fatal(err)
	}
	if got := syncHot(t, restored, dir); got.Err != nil || len(got.Added) != 0 || !slices.Equal(restored.Snapshot(), active) {
		t.Fatal(got)
	}
	if _, err = restored.Snapshot()[1].Observe(frames, closeAt); err == nil {
		t.Fatal("accepted duplicate close")
	}
	if _, err = NewManifestRegistry(original, original); err == nil {
		t.Fatal("duplicate restart identity")
	}
	if err = os.Remove(filepath.Join(dir, "legacy.json")); err != nil {
		t.Fatal(err)
	}
	if got := syncHot(t, restored, dir); got.Err != nil || !slices.Equal(restored.Snapshot(), active) {
		t.Fatal(got)
	}
}

func TestReloadQuarantineAtomic(t *testing.T) {
	dir := t.TempDir()
	r, err := NewManifestRegistry()
	if err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err = os.Symlink(dir, alias); err != nil {
		t.Fatal(err)
	}
	if got := syncHot(t, r, alias); got.Err == nil {
		t.Fatal("accepted linked root")
	}
	path := filepath.Join(dir, "active.json")
	raw := hotManifest("stable", hotHourly)
	write(t, path, raw)
	if got := syncHot(t, r, dir); got.Err != nil {
		t.Fatal(got)
	}
	active := r.Snapshot()
	write(t, filepath.Join(dir, "new.json"), hotManifest("new", hotRotation))
	badPath := filepath.Join(dir, "bad.json")
	for _, bad := range [][]byte{
		raw, []byte("{"), hotManifest("new", hotHourly), hotManifest("unknown", strings.Replace(hotRotation, `"LONG"`, `"SHORT"`, 1)),
		bytes.Replace(raw, []byte(`"version":`), []byte(`"version":1,"version":`), 1),
		bytes.Replace(raw, []byte(`"version":`), []byte(`"Version":`), 1),
		bytes.Replace(raw, []byte(`"fee_bps":25`), []byte(`"fee_bps":-1`), 1),
		hotManifest("oversize", strings.Repeat(" ", 65537)), hotManifest("other", strings.Replace(hotHourly, "v5", "v3", 1)),
	} {
		write(t, badPath, bad)
		got := syncHot(t, r, dir)
		if got.Err == nil || got.Quarantined["bad.json"] == "" || len(got.Added) != 0 || !slices.Equal(active, r.Snapshot()) || !bytes.Equal(read(t, badPath), bad) {
			t.Fatal(got)
		}
	}
	if err = os.Remove(badPath); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(path, badPath); err != nil {
		t.Fatal(err)
	}
	if got := syncHot(t, r, dir); got.Err == nil || got.Quarantined["bad.json"] == "" {
		t.Fatal(got)
	}
	if err = os.Remove(badPath); err != nil {
		t.Fatal(err)
	}
	write(t, path, hotManifest("stable", hotRotation))
	if got := syncHot(t, r, dir); got.Err == nil || got.Quarantined["active.json"] == "" || !slices.Equal(active, r.Snapshot()) {
		t.Fatal(got)
	}
	write(t, path, raw)
	if got := syncHot(t, r, dir); got.Err != nil || !slices.Equal(got.Added, []string{"new"}) {
		t.Fatal(got)
	}
}

func TestReloadNonBlocking(t *testing.T) {
	dir := t.TempDir()
	r := new(ManifestRegistry)
	for i := range 64 {
		packet := hotRotation
		if i%2 == 1 {
			packet = hotPair
		}
		write(t, filepath.Join(dir, fmt.Sprintf("%d.json", i)), hotManifest(fmt.Sprintf("book-%d", i), packet))
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got := <-r.SyncManifestDir(ctx, dir); !errors.Is(got.Err, context.Canceled) {
		t.Fatal(got)
	}
	r.scanning.Lock()
	got := syncHot(t, r, dir)
	r.scanning.Unlock()
	if !errors.Is(got.Err, ErrScanBusy) {
		t.Fatal(got)
	}
	var wg sync.WaitGroup
	stop := make(chan struct{})
	wg.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			n := len(r.Snapshot())
			if n != 0 && n != 64 {
				t.Errorf("partial snapshot %d", n)
				return
			}
		}
	})
	defer func() { close(stop); wg.Wait() }()
	if got = syncHot(t, r, dir); got.Err != nil || len(got.Added) != 64 {
		t.Fatal(got)
	}
}

const hotPair = `{"schema":"crypto-rules/v5.2","venue":"alpaca","symbols":["SOL/USD","BTC/USD"],"timeframe":"1h","position":"LONG","cash":"zero","feature":"pairs_spread_reversion","window":2,"band_mult_bps":12500,"vol_cap_bps":0,"top_k":0,"sizing":"rv20","target_vol_bps":25,"stop":"atr_trail","atr_period":2,"atr_mult_bps":5000}`

func TestReloadV52Atomic(t *testing.T) {
	dir := t.TempDir()
	r := new(ManifestRegistry)
	write(t, filepath.Join(dir, "pair.json"), hotManifest("pair", hotPair))
	if got := syncHot(t, r, dir); got.Err != nil || !slices.Equal(got.Added, []string{"pair"}) {
		t.Fatal(got)
	}
	before := r.Snapshot()
	write(t, filepath.Join(dir, "old.json"), hotManifest("old", hotRotation))
	write(t, filepath.Join(dir, "new.json"), hotManifest("new", hotPair))
	path := filepath.Join(dir, "bad.json")
	for _, packet := range []string{
		strings.Replace(hotPair, "1h", "4h", 1),
		strings.Replace(hotPair, "SOL/USD", "BTC/USD", 1),
		strings.Replace(hotPair, "SOL/USD", "DOGE/USD", 1),
		strings.Replace(hotPair, `,"BTC/USD"`, "", 1),
		strings.Replace(hotPair, `"window":2`, `"window":2,"window":2`, 1),
		strings.Replace(hotPair, `"window":2`, `"window":2.0`, 1),
		strings.Replace(hotPair, "pairs_spread_reversion", "unknown", 1),
		hotPair + "," + hotRotation, hotHourly + "," + hotPair,
	} {
		write(t, path, hotManifest("bad", packet))
		got := syncHot(t, r, dir)
		if got.Err == nil || got.Quarantined["bad.json"] == "" || len(got.Added) != 0 || !slices.Equal(before, r.Snapshot()) {
			t.Fatal(packet, got)
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got := syncHot(t, r, dir); got.Err != nil || !slices.Equal(got.Added, []string{"new", "old"}) || r.Snapshot()[2] != before[0] {
		t.Fatal(got)
	}
}

func TestReloadV52PairRestart(t *testing.T) {
	for _, interval := range []time.Duration{time.Hour, day} {
		t.Run(interval.String(), func(t *testing.T) {
			packet := hotPair
			if interval == day {
				packet = strings.Replace(packet, "1h", "1d", 1)
			}
			dir := t.TempDir()
			r := new(ManifestRegistry)
			write(t, filepath.Join(dir, "a.json"), hotManifest("a", packet))
			if got := syncHot(t, r, dir); got.Err != nil {
				t.Fatal(got)
			}
			a := r.Snapshot()[0]
			if a.Interval() != interval || !slices.Equal(a.Symbols(), []string{"SOL/USD", "BTC/USD"}) {
				t.Fatal(a.Interval(), a.Symbols())
			}
			start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
			frame := func(i int, sol, btc string) []Bar {
				open := start.Add(time.Duration(i) * interval)
				return []Bar{{"SOL/USD", open, sol, sol, sol, sol, "1"}, {"BTC/USD", open, btc, btc, btc, btc, "1"}}
			}
			observe := func(b *ManifestBook, bars []Bar, weight int, stopped bool) {
				t.Helper()
				got, err := b.Observe(bars, bars[0].T.Add(interval))
				want := []rules.AllocationV51{{Symbol: "SOL/USD"}, {Symbol: "BTC/USD", Weight: weight, Stopped: stopped}}
				if err != nil || got.Event != nil || !slices.Equal(got.Targets, want) {
					t.Fatalf("%s %v: got %+v %v, want %+v", b.ID(), bars[0].T, got, err, want)
				}
			}
			for i := range 19 {
				observe(a, frame(i, "100", "100"), 0, false)
			}
			observe(a, frame(19, "200", "100"), 0, false)
			entry := frame(20, "180", "80")
			at := entry[0].T.Add(interval)
			for _, bad := range [][]Bar{entry[:1], {entry[1], entry[0]}, frame(20, "180", "0"), frame(21, "180", "80")} {
				if _, err := a.Observe(bad, at); err == nil {
					t.Fatal("accepted bad frame", bad)
				}
			}
			// SOL/BTC = 2.25 exceeds 1.5 + 1.25*0.5. Inverting the pair
			// would miss the signal. BTC's 20 returns give 573 whole bps.
			observe(a, entry, 573, false)
			write(t, filepath.Join(dir, "b.json"), hotManifest("b", packet))
			restarted, err := NewManifestRegistry(r.Snapshot()...)
			if err != nil {
				t.Fatal(err)
			}
			if got := syncHot(t, restarted, dir); got.Err != nil || !slices.Equal(got.Added, []string{"b"}) {
				t.Fatal(got)
			}
			books := restarted.Snapshot()
			if books[0] != a {
				t.Fatal("replaced active book")
			}
			if _, err = books[0].Observe(entry, at); err == nil {
				t.Fatal("replayed accepted close")
			}
			// Only the incumbent has an entry peak and a trailing stop.
			next := frame(21, "180", "70")
			observe(books[0], next, 0, true)
			observe(books[1], next, 0, false)
		})
	}
}
