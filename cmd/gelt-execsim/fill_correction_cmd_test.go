package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const correctionJSON = `{"synthetic":true,"tier3_locked":true,"events":[
{"kind":"fill","id":"A","qty":1,"price":"100.00"},
{"kind":"fill","id":"B","qty":"1.25","price":100,"settled_qty":"0.5"},
{"kind":"correction","id":"C","replaces":"B","qty":"1","price":"101.00"}]}`

func TestFillCorrectionAuditCLI(t *testing.T) {
	path := filepath.Join(makerTempDir(t), "example.json")
	const want = `{"status":"PASS","synthetic":true,"tier3_locked":true,"fills":[` +
		`{"original_id":"A","id":"A","qty":1,"price":100,"settled_qty":0,"settled_usd":0,"pending_qty":1,"pending_usd":100},` +
		`{"original_id":"B","id":"C","qty":1,"price":101,"settled_qty":0.5,"settled_usd":50,"pending_qty":0.5,"pending_usd":51}],` +
		`"total_qty":2,"total_usd":201}` + "\n"
	retry := strings.Replace(correctionJSON, "]}", `,{"kind":"correction","id":"C","replaces":"B","qty":1.0,"price":101}]}`, 1)
	args := []string{"fill-correction-audit", path}
	for _, data := range []string{correctionJSON, retry, correctionJSON} {
		writeMakerSample(t, path, data)
		var out, diag bytes.Buffer
		if err := run(args, nil, &out, &diag); err != nil || diag.Len() != 0 || out.String() != want {
			t.Fatal(err, diag.String(), out.String())
		}
	}
	if err := run(args, nil, makerBrokenWriter{}, io.Discard); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal(err)
	}
}

func TestFillCorrectionAuditHoldCLI(t *testing.T) {
	root := makerTempDir(t)
	path := filepath.Join(root, "events.json")
	hold := func(args ...string) {
		t.Helper()
		var out, diag bytes.Buffer
		err := run(append([]string{"fill-correction-audit"}, args...), nil, &out, &diag)
		if err == nil || err.Error() != "HOLD" || out.Len() != 0 || diag.Len() != 0 {
			t.Fatal(args, err, out.String(), diag.String())
		}
	}
	for _, change := range [][2]string{
		{`"tier3_locked":true`, `"tier3_locked":false`},
		{`"tier3_locked":true`, `"tier3_locked":false,"tier3_locked":true`},
		{`"synthetic":true,`, ""},
		{`"replaces":"B",`, ""},
		{`"replaces":"B"`, `"replaces":"X"`},
		{`"replaces":"B"`, `"replaces":"X","replaces":"B"`},
		{`"replaces":"B"`, `"replaces":"B","settled_qty":0`},
		{`"id":"C"`, `"id":"A"`},
		{`"id":"C"`, `"id":" "`},
		{`"settled_qty":"0.5"`, `"settled_qty":null`},
		{`"qty":"1"`, `"qty":0`},
		{`"price":"101.00"`, `"price":"1/3"`},
		{`"price":"101.00"`, `"price":-1`},
		{`"kind":"correction"`, `"kind":"fill"`},
		{`"kind":"correction"`, `"kind":"unknown"`},
		{`"kind":"correction"`, `"extra":0,"kind":"correction"`},
		{`]}`, `,{"kind":"correction","id":"D","replaces":"B","qty":1,"price":102}]}`},
		{`]}`, `]} {}`},
	} {
		writeMakerSample(t, path, strings.Replace(correctionJSON, change[0], change[1], 1))
		hold(path)
	}
	writeMakerSample(t, path, correctionJSON)
	hold()
	hold(path, path)
	for _, name := range []string{"x-sealed-holdout-test.json", "SEALED-HOLDOUT-test.json"} {
		blocked := filepath.Join(root, name)
		writeMakerSample(t, blocked, correctionJSON)
		hold(blocked)
	}
	link := filepath.Join(root, "alias.json")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	hold(link)
}
