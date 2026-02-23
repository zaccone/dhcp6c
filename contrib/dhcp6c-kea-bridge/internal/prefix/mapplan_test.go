package prefix

import (
	"testing"

	"dhcp6c-kea-bridge/internal/config"
	"dhcp6c-kea-bridge/internal/dhcp6c"
)

func TestBuildDesiredManaged(t *testing.T) {
	cfg := config.Config{
		ManagedTag: "tag",
		Interfaces: map[string]config.InterfacePlan{
			"ppp0": {
				Pools: []config.PoolPlan{
					{Name: "lan0", SubnetID: 1001, DelegatedPrefixIndex: 0, ChildPrefixLen: 60, ChildIndex: 0, DelegatedLen: 64},
					{Name: "lan1", SubnetID: 1002, DelegatedPrefixIndex: 0, ChildPrefixLen: 60, ChildIndex: 1, DelegatedLen: 64},
				},
			},
		},
	}
	ev, _ := dhcp6c.ParseEventFromEnv(func(k string) string {
		switch k {
		case "IFNAME":
			return "ppp0"
		case "REASON":
			return "REQUEST"
		case "PDINFO":
			return "2001:db8:1200::/56"
		default:
			return ""
		}
	})
	out, err := BuildDesiredManaged(ev, cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(out) != 2 {
		t.Fatalf("expected 2 managed subnets, got %d", len(out))
	}
	if got := out[0].Subnet.String(); got != "2001:db8:1200::/60" {
		t.Fatalf("unexpected subnet0: %s", got)
	}
	if got := out[1].Subnet.String(); got != "2001:db8:1200:10::/60" {
		t.Fatalf("unexpected subnet1: %s", got)
	}
}

func TestBuildDesiredManagedOverlapValidation(t *testing.T) {
	cfg := config.Config{
		Interfaces: map[string]config.InterfacePlan{
			"ppp0": {
				Pools: []config.PoolPlan{{Name: "a", SubnetID: 1, DelegatedPrefixIndex: 0, ChildPrefixLen: 60, ChildIndex: 0}, {Name: "b", SubnetID: 2, DelegatedPrefixIndex: 0, ChildPrefixLen: 60, ChildIndex: 0}},
			},
		},
	}
	ev, _ := dhcp6c.ParseEventFromEnv(func(k string) string {
		switch k {
		case "IFNAME":
			return "ppp0"
		case "REASON":
			return "REQUEST"
		case "PDINFO":
			return "2001:db8:1200::/56"
		default:
			return ""
		}
	})
	if _, err := BuildDesiredManaged(ev, cfg); err == nil {
		t.Fatal("expected overlap/duplicate validation error")
	}
}
