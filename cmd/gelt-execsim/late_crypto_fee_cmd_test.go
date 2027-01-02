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

const feeCommand = "late-crypto-fee-audit"
const debitJSON = `{"event_id":"e","fill_id":"f","posted_at":"2024-04-02T12:00:01Z","fee_usd":"0.25"}`
const feeJSON = `{"synthetic":true,"tier3_locked":true,"as_of":"2024-04-02T12:00:01Z",
"settled_cash_usd":"150","total_btc":"0.001207247","tolerance_usd":"0.01",
"fills":[{"fill_id":"f","symbol":"BTC/USD","filled_at":"2024-04-02T12:00:00Z","expected_fee_usd":"0.25","worst_case_fee_usd":"0.40"}],
"fee_debits":[` + debitJSON + `]}`

func TestLateCryptoFeeCLI(t *testing.T) {
	path := filepath.Join(makerTempDir(t), "fees.json")
	const clear = `{"status":"CLEAR","synthetic":true,"tier3_locked":true,"as_of":"2024-04-02T12:00:01Z",` +
		`"owner_btc_floor":0.000207247,"strategy_btc":0.001,"posted_usd":0.25,"pending_reserve_usd":0,"spendable_usd":99.75,` +
		`"fills":[{"fill_id":"f","symbol":"BTC/USD","state":"MATCHED","event_id":"e","late":true,"posted_usd":0.25,"pending_reserve_usd":0}]}` + "\n"
	const hold = `{"status":"HOLD","synthetic":true,"tier3_locked":true,"as_of":"2024-04-02T12:00:00Z",` +
		`"owner_btc_floor":0.000207247,"strategy_btc":0.001,"posted_usd":0,"pending_reserve_usd":0.4,"spendable_usd":99.6,` +
		`"fills":[{"fill_id":"f","symbol":"BTC/USD","state":"PENDING","late":false,"posted_usd":0,"pending_reserve_usd":0.4}]}` + "\n"
	before := strings.Replace(feeJSON, "12:00:01", "12:00:00", 1)
	duplicate := strings.Replace(feeJSON, debitJSON, debitJSON+","+debitJSON, 1)
	immediate := strings.Replace(feeJSON, `"posted_at":"2024-04-02T12:00:01Z"`, `"posted_at":"2024-04-02T12:00:00Z"`, 1)
	args := []string{feeCommand, path}
	for _, tc := range []struct {
		data, want string
		held       bool
	}{
		{before, hold, true}, {strings.Replace(before, debitJSON, "", 1), hold, true},
		{feeJSON, clear, false}, {duplicate, clear, false}, {feeJSON, clear, false},
		{immediate, strings.Replace(clear, `"late":true`, `"late":false`, 1), false},
	} {
		writeMakerSample(t, path, tc.data)
		var out, diag bytes.Buffer
		err := run(args, nil, &out, &diag)
		if (err != nil) != tc.held || err != nil && err.Error() != "HOLD" || out.String() != tc.want || diag.Len() != 0 {
			t.Fatal(err, out.String(), diag.String())
		}
	}
	if err := run(args, nil, makerBrokenWriter{}, io.Discard); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal(err)
	}
}

func TestLateCryptoFeeCLIRefusals(t *testing.T) {
	dir := makerTempDir(t)
	path := filepath.Join(dir, "fees.json")
	refuse := func(args ...string) {
		t.Helper()
		var out, diag bytes.Buffer
		err := run(append([]string{feeCommand}, args...), nil, &out, &diag)
		if err == nil || err.Error() != "HOLD" || out.Len() != 0 || diag.Len() != 0 {
			t.Fatal(args, err, out.String(), diag.String())
		}
	}
	for _, change := range [][2]string{
		{`"tier3_locked":true`, `"tier3_locked":false`},
		{`"tier3_locked":true`, `"tier3_locked":false,"tier3_locked":true`},
		{`"synthetic":true`, `"synthetic":false`},
		{"BTC/USD", "BTC"}, {"0.001207247", "0.000207246"},
		{`"expected_fee_usd":"0.25",`, ""}, {`"expected_fee_usd":"0.25"`, `"expected_fee_usd":null`},
		{`"expected_fee_usd":"0.25"`, `"fee_status":"confirmed"`},
		{`"expected_fee_usd":"0.25"`, `"expected_fee_usd":-1`},
		{`"fee_usd":"0.25"`, `"fee_usd":-1`}, {`,"fee_usd":"0.25"`, ""},
		{`"fee_usd":"0.25"`, `"fee_usd":0,"fee_usd":"0.25"`},
		{`"fee_usd":"0.25"`, `"fee_usd":"1/3"`},
		{debitJSON, strings.Replace(debitJSON, `"f"`, `"missing"`, 1)},
		{debitJSON, debitJSON + "," + strings.Replace(debitJSON, "0.25", "0.24", 1)},
		{debitJSON, debitJSON + "," + strings.Replace(debitJSON, `"e"`, `"other"`, 1)},
		{`"tolerance_usd":"0.01"`, `"tolerance_usd":-1`}, {`"fee_debits":`, `"x":0,"fee_debits":`},
		{feeJSON, feeJSON + "{}"},
	} {
		writeMakerSample(t, path, strings.Replace(feeJSON, change[0], change[1], 1))
		refuse(path)
	}
	writeMakerSample(t, path, feeJSON)
	refuse()
	refuse(path, path)
	blocked := filepath.Join(dir, "SEALED-HOLDOUT-synthetic.json")
	writeMakerSample(t, blocked, feeJSON)
	refuse(blocked)
	link := filepath.Join(dir, "alias.json")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	refuse(link)
	parent := filepath.Join(dir, "sealed-holdout-synthetic")
	if err := os.Mkdir(parent, 0700); err != nil {
		t.Fatal(err)
	}
	writeMakerSample(t, filepath.Join(parent, "fees.json"), feeJSON)
	refuse(filepath.Join(parent, "fees.json"))
	t.Chdir(parent)
	refuse("fees.json")
}
