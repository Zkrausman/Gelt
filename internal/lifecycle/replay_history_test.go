package lifecycle

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"syscall"
	"testing"
)

func TestReplayHistoryIsolation(t *testing.T) {
	dir, cold := t.TempDir(), t.TempDir()
	p := read(t, "../../cmd/gelt-lifecycle/policy.simulated.json")
	var cache ReplayHistory
	for i, dd := range []string{"0", "0", "0.26", "0.26"} {
		f, e, at := inputs(i/2, dd, "current", "5")
		e = bytes.Replace(e, []byte(`[{`), []byte(`[{"shadow_forward_days":7,"shadow_trades":15,`), 1)
		if i > 0 {
			want, err := Preview(cold, p, f, e, at)
			if err != nil {
				t.Fatal(err)
			}
			got, err := cache.Preview(dir, p, f, e, at)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("step %d preview differs: %v", i, err)
			}
			if i == 2 && (got.Latest["alpha"].To != demoted || got.Latest["alpha"].From != paper || !got.Snapshot.Locked) {
				t.Fatal("lost risk-reducing demotion", got)
			}
			got.Committed[0].Metrics["bar_unix"] = "0"
			got.Committed[0].Key = ""
			got.Latest["alpha"].Metrics["stale"] = "1"
			clear(got.Latest)
			clear(got.Snapshot.Recent)
		}
		want, err := Run(cold, p, f, e, at)
		if err != nil || want != 1-i%2 {
			t.Fatal(i, want, err)
		}
		if n, err := cache.Run(dir, p, f, e, at); err != nil || n != want {
			t.Fatal(i, n, err)
		}
		for _, name := range []string{"receipts.jsonl", "binding.json", "snapshot.json"} {
			if !bytes.Equal(read(t, filepath.Join(dir, name)), read(t, filepath.Join(cold, name))) {
				t.Fatalf("step %d changed %s", i, name)
			}
		}
	}
}

func TestReplayHistoryRechecksJournal(t *testing.T) {
	dir := t.TempDir()
	p := read(t, "../../cmd/gelt-lifecycle/policy.simulated.json")
	journal, binding := filepath.Join(dir, "receipts.jsonl"), filepath.Join(dir, "binding.json")
	write := func(path string, data []byte) {
		t.Helper()
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	var cache ReplayHistory
	f, e, at := inputs(0, "0", "current", "5")
	if _, err := cache.Run(dir, p, f, e, at); err != nil {
		t.Fatal(err)
	}
	first := read(t, binding)
	f, e, at = inputs(1, "0", "current", "5")
	if _, err := cache.Run(dir, p, f, e, at); err != nil {
		t.Fatal(err)
	}
	data, pin := read(t, journal), read(t, binding)
	lines := bytes.SplitAfter(data, []byte("\n"))
	prime := func() {
		t.Helper()
		write(journal, data)
		write(binding, pin)
		if _, err := cache.Preview(dir, p, f, e, at); err != nil {
			t.Fatal(err)
		}
	}
	reject := func(policy []byte) {
		t.Helper()
		before := read(t, journal)
		if _, err := cache.Preview(dir, policy, f, e, at); err == nil {
			t.Fatal("preview accepted invalid history")
		}
		if _, err := cache.Run(dir, policy, f, e, at); err == nil || !bytes.Equal(before, read(t, journal)) {
			t.Fatal("commit accepted or modified invalid history")
		}
	}
	prime()
	reject(append(bytes.Clone(p), ' '))
	write(journal, lines[0])
	reject(p)
	prime()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	lock, err := root.Open(".")
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	reject(p)
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}

	// Even with a matching checkpoint hash, changed bytes need the full
	// structural checks. Include an invalid suffix after an unchanged prefix.
	for name, bad := range map[string][]byte{
		"reordered":           bytes.Join([][]byte{lines[1], lines[0]}, nil),
		"stale sequence":      bytes.Replace(data, []byte(`"seq":2`), []byte(`"seq":1`), 1),
		"wrong key":           bytes.Replace(data, []byte(`"idempotency_key":"`), []byte(`"idempotency_key":"0`), 1),
		"duplicate field":     bytes.Replace(data, []byte(`"seq":1`), []byte(`"seq":1,"seq":1`), 1),
		"noncanonical metric": bytes.Replace(data, []byte(`"volatility":"0"`), []byte(`"volatility":"0.0"`), 1),
		"duplicate suffix":    bytes.Join([][]byte{data, lines[1]}, nil),
	} {
		t.Log(name)
		prime()
		var cp checkpoint
		if err := json.Unmarshal(pin, &cp); err != nil || bytes.Equal(bad, data) {
			t.Fatal("invalid test fixture", err)
		}
		cp.Size, cp.Hash = len(bad), fmt.Sprintf("%x", sha256.Sum256(bad))
		write(journal, bad)
		if err := replace(dir, "binding.json", cp); err != nil {
			t.Fatal(err)
		}
		reject(p)
	}

	// Simulate a synced receipt followed by a torn write before the
	// checkpoint rename. The valid part must not leak from a failed extend.
	write(journal, lines[0])
	write(binding, first)
	if _, err := cache.Preview(dir, p, f, e, at); err != nil {
		t.Fatal(err)
	}
	write(journal, bytes.Join([][]byte{data, []byte("{")}, nil))
	reject(p)
	write(journal, data)
	if _, err := cache.Preview(dir, p, f, e, at); err == nil {
		t.Fatal("preview accepted incomplete checkpoint")
	}
	if n, err := cache.Run(dir, p, f, e, at); err != nil || n != 0 ||
		!bytes.Equal(data, read(t, journal)) || !bytes.Equal(pin, read(t, binding)) {
		t.Fatal("failed to recover complete suffix exactly once", n, err)
	}
	if _, err := Preview(dir, p, f, e, at); err != nil {
		t.Fatal("cold restart", err)
	}
}
