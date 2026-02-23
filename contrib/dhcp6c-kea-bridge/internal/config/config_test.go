package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadYAMLSubset(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cfg.yaml")
	if err := os.WriteFile(path, []byte(`
kea:
  url: "http://127.0.0.1:8000/"
  service: "dhcp6"
managed_tag: "bridge"
state_file: "`+filepath.Join(dir, "state.json")+`"
interfaces:
  ppp0:
    pools:
      - name: "lan0"
        subnet_id: 1001
        delegated_prefix_index: 0
        child_prefix_len: 60
        child_index: 0
`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Kea.URL == "" || len(cfg.Interfaces) == 0 {
		t.Fatalf("unexpected parsed config: %#v", cfg)
	}
}
