package dhcp6c

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
)

type Event struct {
	IFName    string
	Reason    string
	Delegated []netip.Prefix
}

var validReasons = []string{"INFOREQ", "REQUEST", "RENEW", "REBIND", "RELEASE", "EXIT"}

func ParseEventFromEnv(getenv func(string) string) (Event, error) {
	ev := Event{
		IFName: strings.TrimSpace(getenv("IFNAME")),
		Reason: strings.TrimSpace(getenv("REASON")),
	}
	if ev.IFName == "" {
		return Event{}, fmt.Errorf("missing IFNAME")
	}
	if !slices.Contains(validReasons, ev.Reason) {
		return Event{}, fmt.Errorf("invalid REASON %q", ev.Reason)
	}

	pdinfo := strings.TrimSpace(getenv("PDINFO"))
	if pdinfo == "" {
		return ev, nil
	}

	seen := map[string]struct{}{}
	parts := strings.Fields(pdinfo)
	ev.Delegated = make([]netip.Prefix, 0, len(parts))
	for _, p := range parts {
		prefix, err := netip.ParsePrefix(p)
		if err != nil {
			return Event{}, fmt.Errorf("invalid PDINFO prefix %q: %w", p, err)
		}
		prefix = prefix.Masked()
		key := prefix.String()
		if _, ok := seen[key]; ok {
			return Event{}, fmt.Errorf("duplicate delegated prefix %q", key)
		}
		seen[key] = struct{}{}
		ev.Delegated = append(ev.Delegated, prefix)
	}

	slices.SortFunc(ev.Delegated, func(a, b netip.Prefix) int {
		if a.Bits() != b.Bits() {
			if a.Bits() < b.Bits() {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Addr().String(), b.Addr().String())
	})

	return ev, nil
}
