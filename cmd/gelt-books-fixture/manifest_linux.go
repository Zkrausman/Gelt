package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"gelt/internal/books"
	"gelt/pkg/rules"
	"gelt/pkg/shadow"
)

type manifestEntry struct {
	ID     string `json:"strategy_id"`
	Digest string `json:"sha256"`
	Packet string `json:"packet_path,omitempty"`
	Pause  *int   `json:"pause_at,omitempty"`
}
type replayManifest struct {
	Schema     string          `json:"schema"`
	Pair       string          `json:"symbol"`
	Cadence    string          `json:"cadence"`
	Provenance string          `json:"tape_origin"`
	Stop       *int            `json:"stop_at,omitempty"`
	Entries    []manifestEntry `json:"strategies"`
}

func hashReplay(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func loadReplay(path string, raw, tape []byte) (replayManifest, shadow.ReplayTape, []*lane, error) {
	var m replayManifest
	var t shadow.ReplayTape
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if !rules.UnambiguousJSON(raw) || d.Decode(&m) != nil || m.Schema != "gelt.synthetic.replay.v1" || m.Pair != books.Pair || len(m.Entries) == 0 || len(m.Entries) > 64 || m.Provenance != "synthetic" && m.Provenance != "native-local-offline-only" {
		return m, t, nil, errors.New("invalid replay manifest")
	}
	step := map[string]time.Duration{"1h": time.Hour, "5m": 5 * time.Minute, "1d": 24 * time.Hour}[m.Cadence]
	t, err := shadow.ParseReplayTape(tape, step)
	if err != nil {
		return m, t, nil, err
	}
	validIndex := func(i *int) bool { return i == nil || *i >= 0 && *i < t.Count }
	if !validIndex(m.Stop) {
		return m, t, nil, errors.New("invalid stop_at")
	}
	seen := map[string]bool{}
	var registry rules.Registry
	var lanes []*lane
	for i, e := range m.Entries {
		if seen[e.ID] || !validIndex(e.Pause) {
			return m, t, nil, fmt.Errorf("strategy %d: duplicate strategy_id or invalid pause_at", i)
		}
		seen[e.ID] = true
		l := &lane{entry: e}
		if e.ID == books.Fixed {
			if e.Packet != "" || e.Digest != books.FixedDigest {
				return m, t, nil, errors.New("invalid BRK150 digest or packet")
			}
		} else {
			if e.Packet == "" {
				return m, t, nil, errors.New("missing packet_path")
			}
			// #nosec G304 -- explicit local fixture input relative to the manifest.
			l.packet, err = os.ReadFile(filepath.Join(filepath.Dir(path), e.Packet))
			if err != nil {
				return m, t, nil, fmt.Errorf("strategy %d: cannot read packet", i)
			}
			r := registry.Compile(l.packet)
			if r.Status != rules.Accepted || r.Digest != e.Digest || r.Config.StrategyID != e.ID {
				return m, t, nil, fmt.Errorf("strategy %d: invalid FLEET-498 packet, identity or digest", i)
			}
			l.config = r.Config
			if m.Provenance != "synthetic" && r.Config.Rights != m.Provenance {
				return m, t, nil, fmt.Errorf("strategy %d: tape rights mismatch", i)
			}
		}
		lanes = append(lanes, l)
	}
	return m, t, lanes, nil
}

func manifestCLI(args []string, out, log io.Writer) error {
	flags := flag.NewFlagSet("gelt-books-fixture", flag.ContinueOnError)
	flags.SetOutput(log)
	manifest := flags.String("manifest", "", "replay manifest")
	tape := flags.String("tape", "", "BTC/USD OHLCV array or JSONL")
	dest := flags.String("out", "", "new receipt file (default stdout)")
	restart := flags.Int("restart-at", -1, "reopen before zero-based row")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || *manifest == "" || *tape == "" {
		return errors.New("expected --manifest and --tape")
	}
	// #nosec G304 -- caller-selected local offline inputs.
	raw, err := os.ReadFile(*manifest)
	if err != nil {
		return err
	}
	// #nosec G304 -- caller-selected local offline inputs.
	data, err := os.ReadFile(*tape)
	if err != nil {
		return err
	}
	m, t, lanes, err := loadReplay(*manifest, raw, data)
	if err != nil {
		return err
	}
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "restart-at" && (*restart < 0 || *restart >= t.Count) {
			err = errors.New("restart-at outside tape")
		}
	})
	if err != nil {
		return err
	}
	for _, g := range t.Gaps {
		if err = json.NewEncoder(log).Encode(g); err != nil {
			return err
		}
	}
	root, err := os.MkdirTemp("", "books-replay-*")
	if err != nil {
		return err
	}
	result, runErr := runManifest(root, m, t, lanes, *restart)
	if err = errors.Join(runErr, os.RemoveAll(root)); err != nil {
		return err
	}
	result.ManifestSHA256 = hashReplay(raw)
	result.TapeSHA256 = hashReplay(data)
	if *dest == "" {
		return json.NewEncoder(out).Encode(result)
	}
	// #nosec G304 -- exclusive create prevents overwriting input or prior evidence.
	file, err := os.OpenFile(*dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	return errors.Join(json.NewEncoder(file).Encode(result), file.Sync(), file.Close())
}
