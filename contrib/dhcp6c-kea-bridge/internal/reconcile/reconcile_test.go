package reconcile

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/netip"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"dhcp6c-kea-bridge/internal/config"
	"dhcp6c-kea-bridge/internal/dhcp6c"
	"dhcp6c-kea-bridge/internal/kea"
	"dhcp6c-kea-bridge/internal/state"
)

type rt func(*http.Request) (*http.Response, error)

func (f rt) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestReconcileRequestThenNoopThenExit(t *testing.T) {
	var mu sync.Mutex
	current := map[string]any{"Dhcp6": map[string]any{"subnet6": []any{map[string]any{"id": 77, "subnet": "2001:db8:ffff::/64"}}}}

	hc := &http.Client{Transport: rt(func(r *http.Request) (*http.Response, error) {
		var req map[string]any
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			return nil, err
		}
		cmd, _ := req["command"].(string)
		mu.Lock()
		defer mu.Unlock()
		var payload []byte
		switch cmd {
		case "config-get":
			payload, _ = json.Marshal([]map[string]any{{"result": 0, "text": "ok", "arguments": current}})
		case "config-test":
			payload, _ = json.Marshal([]map[string]any{{"result": 0, "text": "ok"}})
		case "config-set":
			args, _ := req["arguments"].(map[string]any)
			current = args
			payload, _ = json.Marshal([]map[string]any{{"result": 0, "text": "ok"}})
		default:
			payload, _ = json.Marshal([]map[string]any{{"result": 1, "text": "unknown"}})
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(payload)), Header: make(http.Header)}, nil
	})}

	cfg := config.Config{
		Kea:        config.KeaConfig{URL: "http://kea.local/", Service: "dhcp6", TimeoutSeconds: 2},
		ManagedTag: "dhcp6c-kea-bridge",
		StateFile:  filepath.Join(t.TempDir(), "state.json"),
		Interfaces: map[string]config.InterfacePlan{
			"ppp0": {
				Pools: []config.PoolPlan{{Name: "lan0", SubnetID: 1001, DelegatedPrefixIndex: 0, ChildPrefixLen: 60, ChildIndex: 0, DelegatedLen: 64}},
			},
		},
	}
	st, err := state.New(cfg.StateFile)
	if err != nil {
		t.Fatal(err)
	}
	client := kea.NewClientWithHTTPClient(cfg.Kea.URL, "dhcp6", hc)

	evReq := dhcp6c.Event{IFName: "ppp0", Reason: "REQUEST", Delegated: mustPrefixes(t, "2001:db8:1200::/56")}
	changed, err := Reconcile(context.Background(), evReq, cfg, st, client)
	if err != nil {
		t.Fatalf("request reconcile failed: %v", err)
	}
	if !changed {
		t.Fatal("expected change on REQUEST")
	}

	changed, err = Reconcile(context.Background(), evReq, cfg, st, client)
	if err != nil {
		t.Fatalf("second request reconcile failed: %v", err)
	}
	if changed {
		t.Fatal("expected no change on idempotent REQUEST")
	}

	evExit := dhcp6c.Event{IFName: "ppp0", Reason: "EXIT"}
	changed, err = Reconcile(context.Background(), evExit, cfg, st, client)
	if err != nil {
		t.Fatalf("exit reconcile failed: %v", err)
	}
	if !changed {
		t.Fatal("expected cleanup change on EXIT")
	}
}

func TestReconcileConfigTestFailure(t *testing.T) {
	hc := &http.Client{Timeout: 2 * time.Second, Transport: rt(func(r *http.Request) (*http.Response, error) {
		var req map[string]any
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			return nil, err
		}
		cmd, _ := req["command"].(string)
		var payload []byte
		switch cmd {
		case "config-get":
			payload, _ = json.Marshal([]map[string]any{{"result": 0, "text": "ok", "arguments": map[string]any{"Dhcp6": map[string]any{"subnet6": []any{}}}}})
		case "config-test":
			payload, _ = json.Marshal([]map[string]any{{"result": 1, "text": "invalid"}})
		default:
			payload, _ = json.Marshal([]map[string]any{{"result": 0, "text": "ok"}})
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(payload)), Header: make(http.Header)}, nil
	})}

	cfg := config.Config{
		Kea:        config.KeaConfig{URL: "http://kea.local/", Service: "dhcp6", TimeoutSeconds: 2},
		ManagedTag: "dhcp6c-kea-bridge",
		StateFile:  filepath.Join(t.TempDir(), "state.json"),
		Interfaces: map[string]config.InterfacePlan{"ppp0": {Pools: []config.PoolPlan{{Name: "lan0", SubnetID: 1001, DelegatedPrefixIndex: 0, ChildPrefixLen: 60, ChildIndex: 0, DelegatedLen: 64}}}},
	}
	st, _ := state.New(cfg.StateFile)
	client := kea.NewClientWithHTTPClient(cfg.Kea.URL, "dhcp6", hc)
	evReq := dhcp6c.Event{IFName: "ppp0", Reason: "REQUEST", Delegated: mustPrefixes(t, "2001:db8:1200::/56")}
	if _, err := Reconcile(context.Background(), evReq, cfg, st, client); err == nil {
		t.Fatal("expected config-test failure")
	}
}

func mustPrefixes(t *testing.T, ps ...string) []netip.Prefix {
	t.Helper()
	out := make([]netip.Prefix, 0, len(ps))
	for _, s := range ps {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			t.Fatalf("parse prefix %s: %v", s, err)
		}
		out = append(out, p)
	}
	return out
}
