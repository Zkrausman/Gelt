package barbell500

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"testing"
)

const batch17Digest = "64de1d7730dcfcbe3a469747483b36629915a6e4eec7f821581e61cf77b854b6"

type batch17Episode struct {
	Count int
	Dates []string
}

type batch17Row struct {
	Strategy, Crypto, Venue string
	Lag, Stress             int
	Final                   string `json:"final_usd"`
	ETFTrips                int    `json:"etf_trips"`
	CryptoTrips             int    `json:"crypto_trips"`
	ETFFees                 string `json:"etf_fees_usd"`
	CryptoFees              string `json:"crypto_fees_usd"`
	Account                 struct {
		Exact      map[string]string
		Hard, Peak batch17Episode
	}
}

// Check the frozen oracle even on hosts without the private Train+Val cache.
func batch17Oracle(t *testing.T) map[string][3]batch17Row {
	t.Helper()
	data, err := os.ReadFile("../../docs/research/batch17-decorrelation-volcap-bench.json")
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != batch17Digest {
		t.Fatal("Batch 17 report pin mismatch", err)
	}
	var report struct {
		Status, Route, Scope string
		Tier3Locked          bool `json:"tier3_locked"`
		HoldoutAccessed      bool `json:"holdout_accessed"`
		Days                 int
		Barbell              []batch17Row
	}
	if json.Unmarshal(data, &report) != nil || report.Status != "NOT_QUALIFIED" ||
		report.Route != Route || report.Scope != "Train+Val" || !report.Tier3Locked ||
		report.HoldoutAccessed || report.Days != (end-start)/day {
		t.Fatal("unexpected Batch 17 scope")
	}
	rows := make(map[string][3]batch17Row)
	for _, r := range report.Barbell {
		if r.Strategy != "macro6_lowvol_60" || r.Crypto != "crypto_55_20_volcap" || r.Lag != 0 {
			continue
		}
		tiers := rows[r.Venue]
		if (r.Venue != "coinbase" && r.Venue != "alpaca") || r.Stress < 1 || r.Stress > 3 || tiers[r.Stress-1].Stress != 0 {
			t.Fatal("unexpected or duplicate Batch 17 scenario")
		}
		tiers[r.Stress-1] = r
		rows[r.Venue] = tiers
	}
	for _, venue := range []string{"coinbase", "alpaca"} {
		for _, r := range rows[venue] {
			if r.Stress == 0 {
				t.Fatal("missing Batch 17 scenario", venue)
			}
		}
	}
	return rows
}

// Check every frozen zero-lag row independently of private cache availability.
func TestBatch17Oracle(t *testing.T) {
	t.Parallel()
	for venue, tiers := range batch17Oracle(t) {
		for _, r := range tiers {
			final, ok := new(big.Rat).SetString(r.Final)
			net, valid := new(big.Rat).SetString(r.Account.Exact["net"])
			if !ok || !valid || final.Cmp(new(big.Rat).Mul(big.NewRat(500, 1),
				new(big.Rat).Add(net, big.NewRat(1, 1)))) != 0 {
				t.Fatalf("%s stress %d: inconsistent exact equity and return", venue, r.Stress)
			}
		}
	}
}
