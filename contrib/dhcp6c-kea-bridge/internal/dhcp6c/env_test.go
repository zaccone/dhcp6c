package dhcp6c

import "testing"

func TestParseEventFromEnv(t *testing.T) {
	env := map[string]string{
		"IFNAME": "ppp0",
		"REASON": "REQUEST",
		"PDINFO": "2001:db8:1200::/56 2001:db8:1300::/56",
	}
	e, err := ParseEventFromEnv(func(k string) string { return env[k] })
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if e.IFName != "ppp0" || e.Reason != "REQUEST" {
		t.Fatalf("unexpected event: %#v", e)
	}
	if len(e.Delegated) != 2 {
		t.Fatalf("expected 2 delegated prefixes")
	}
}

func TestParseEventDuplicatePDINFO(t *testing.T) {
	env := map[string]string{
		"IFNAME": "ppp0",
		"REASON": "REQUEST",
		"PDINFO": "2001:db8:1200::/56 2001:db8:1200::/56",
	}
	if _, err := ParseEventFromEnv(func(k string) string { return env[k] }); err == nil {
		t.Fatal("expected duplicate error")
	}
}

func TestParseEventMalformedPDINFO(t *testing.T) {
	env := map[string]string{
		"IFNAME": "ppp0",
		"REASON": "REQUEST",
		"PDINFO": "not-a-prefix",
	}
	if _, err := ParseEventFromEnv(func(k string) string { return env[k] }); err == nil {
		t.Fatal("expected malformed prefix error")
	}
}

func TestParseEventUnknownReason(t *testing.T) {
	env := map[string]string{"IFNAME": "ppp0", "REASON": "BOGUS"}
	if _, err := ParseEventFromEnv(func(k string) string { return env[k] }); err == nil {
		t.Fatal("expected reason validation error")
	}
}
