package lifecycle

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"testing"
)

func TestPillar2Lifecycle(t *testing.T) {
	var v struct {
		SHA256                      map[string]string
		Trace, Allocation, Recovery [][]string
		Observe                     map[string][]string
	}
	digest := func(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
	b := read(t, "../../testdata/pillar2_oracle_vectors.json")
	if digest(b) != "326f0b999a6fb2ca1c503b15fad418e05a7a2caf82036b636ec96e94e02e23aa" || json.Unmarshal(b, &v) != nil || digest(example(t)) != v.SHA256["policy"] {
		t.Fatal("fixture")
	}
	dir := t.TempDir()
	var journal []byte
	seq := 0
	for _, tc := range v.Trace {
		day, err := strconv.Atoi(tc[0])
		if err != nil {
			t.Fatal(err)
		}
		x := v.Observe[tc[1]]
		n := 1
		if tc[2] == "=" {
			n = 0
		}
		s := tick(t, dir, day, x[0], x[1], x[2], 0, n)
		data := read(t, filepath.Join(dir, "receipts.jsonl"))
		var pin checkpoint
		seq += n
		if len(s.Recent) != seq || json.Unmarshal(read(t, filepath.Join(dir, "binding.json")), &pin) != nil || pin.Size != len(data) || pin.Hash != digest(data) {
			t.Fatal(tc)
		}
		r := s.Recent[seq-1]
		reset, has := pin.CooldownResets["alpha"]
		if !s.Locked || r.Seq != seq || s.Stages["alpha"] != r.To || has != (tc[3] == "reset") || has && reset != r.Key {
			t.Fatal(tc, r, pin)
		}
		if n == 0 && !bytes.Equal(journal, data) || n == 1 && (r.To != tc[2] || r.Reason != tc[3] || r.Metrics["clean_bars"] != tc[4]) {
			t.Fatal(tc, r)
		}
		if r.To != paper && (s.Cash != one || len(s.Allocations) != 0) || r.To == paper && (len(s.Allocations) != 1 || s.Allocations["alpha"].String() != "0.45" || s.Cash.String() != "0.55") {
			t.Fatal(tc, s)
		}
		journal = data
	}
	p, err := parsePolicy(example(t))
	if err != nil {
		t.Fatal(err)
	}
	stages := map[string]string{paper: "P", demoted: "D", shadow: "S"}
	for cooldown, tc := range v.Recovery {
		p.Cooldown = cooldown
		h := history{latest: map[string]Receipt{}, keys: map[string]bool{}}
		pin := checkpoint{Gaps: map[string]bool{}, CooldownResets: map[string]string{}}
		for i, k := range []string{"edge", "both", "edge", "edge", "edge", "edge"} {
			x := v.Observe[k]
			f, e, at := inputs(max(0, i-1), x[0], x[1], x[2])
			fleet, rows, err := parseInputs(f, e)
			if err != nil {
				t.Fatal(err)
			}
			s, err := h.evaluate(fleet, rows, p, at, &pin)
			if err != nil || len(s.Recent) != i+1 {
				t.Fatal(tc, i, err)
			}
			r := s.Recent[i]
			if stages[r.To]+r.Metrics["clean_bars"] != tc[i] {
				t.Fatal(cooldown, i, r)
			}
		}
	}
	for _, a := range v.Allocation {
		p := policy{Allocator: a[0]}
		if json.Unmarshal([]byte(a[1]), &p.Cap) != nil || json.Unmarshal([]byte(a[2]), &p.Reserve) != nil {
			t.Fatal(a)
		}
		for _, perm := range []string{"abc", "acb", "bac", "bca", "cab", "cba"} {
			rows := map[string]Receipt{"other": {To: shadow}}
			for _, id := range perm {
				rows[string(id)] = Receipt{To: paper, Metrics: map[string]string{"volatility": a[3+id-'a']}}
			}
			w, c, err := allocate(p, rows)
			if err != nil || c.String() != a[9] || c.Cmp(p.Reserve) < 0 {
				t.Fatal(a, perm, w, c, err)
			}
			sum := decimal{}
			for i, id := range "abc" {
				val, ok := w[string(id)]
				want := a[6+i]
				if ok != (want != "-") || ok && (val.String() != want || val.Sign() < 0 || val.Cmp(p.Cap) > 0) {
					t.Fatal(a, perm, w)
				}
				sum = sum.Add(val)
				delete(w, string(id))
			}
			if len(w) != 0 || sum.Cmp(one) > 0 || sum.Add(c) != one {
				t.Fatal(a, perm, w, c)
			}
		}
	}
}
