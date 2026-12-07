package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestFixedDemoCLI(t *testing.T) {
	var out, diagnostic bytes.Buffer
	if code := run(nil, &out, &diagnostic); code != 0 || diagnostic.Len() != 0 {
		t.Fatalf("code=%d stderr=%q", code, diagnostic.String())
	}
	for _, want := range []string{"FIXED FICTIONAL INPUTS ONLY", "European vanilla model", "fictional-call-no-dividend", "theoretical value=10.450583572", "model-inverted IV=0.200000000", "fictional-put-continuous-yield", "theoretical value=16.461056729", "model-inverted IV=0.250000000", "fictional-expiry", "delta=N/A gamma=N/A vega=N/A theta=N/A rho=N/A IV=N/A", "not a volatility forecast"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q", want)
		}
	}
	out.Reset()
	if code := run([]string{"100", "100", "private-canary"}, &out, &diagnostic); code != 1 || out.Len() != 0 || diagnostic.String() != help {
		t.Fatalf("unexpected operands accepted: %d", code)
	}
	diagnostic.Reset()
	if code := run([]string{"--help"}, &out, &diagnostic); code != 0 || out.String() != help || diagnostic.Len() != 0 {
		t.Fatal("static help failed")
	}
}
