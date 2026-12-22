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
		write(t, filepath.Join(dir, fmt.Sprintf("%d.json", i)), hotManifest(fmt.Sprintf("book-%d", i), hotRotation))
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
