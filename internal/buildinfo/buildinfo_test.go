package buildinfo

import (
	"encoding/json"
	"runtime/debug"
	"testing"
)

func TestProvenance(t *testing.T) {
	base := Metadata{Version: "dev", Commit: "unknown"}
	if base.withVCS(nil) != base || base.String() != "dev (commit unknown)" {
		t.Fatal(base)
	}
	vcs := []debug.BuildSetting{
		{Key: "vcs.revision", Value: "abcdef1234567890"},
		{Key: "vcs.modified", Value: "true"},
		{Key: "vcs.time", Value: "2025-01-01T00:00:00Z"},
	}
	got := base.withVCS(vcs)
	if got.String() != "dev-dirty (commit abcdef123456, built 2025-01-01T00:00:00Z)" {
		t.Fatal(got)
	}
	b, err := json.Marshal(got)
	if err != nil || string(b) != `{"build_version":"dev-dirty","git_commit":"abcdef123456","build_time":"2025-01-01T00:00:00Z"}` {
		t.Fatal(err, string(b))
	}
	stamped := Metadata{"v0.2.0-dirty", "explicit", "custom"}
	if stamped.withVCS(vcs) != stamped || String() != Info().String() {
		t.Fatal("overrode linker stamps")
	}
	vcs[0].Value, vcs[1].Value = "abc", "false"
	if got := base.withVCS(vcs); got.Version != "dev" || got.Commit != "abc" {
		t.Fatal(got)
	}
}
