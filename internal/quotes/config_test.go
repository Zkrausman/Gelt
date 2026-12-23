package quotes_test

import (
	"os"
	"path/filepath"
	"testing"

	"gelt/pkg/shadow"
)

// Exercise the public default without importing the provider adapter.
func TestStandaloneConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".gelt")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mcp.json"), []byte(`{"server_url":"https://fixture.invalid"}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := shadow.DefaultEnsembleConfig(nil).MCPConfig
	if cfg == nil || cfg.ServerURL != "https://fixture.invalid" {
		t.Fatal("standalone config missing")
	}
}
