package reconcile

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/netip"
	"sort"
	"strings"

	"dhcp6c-kea-bridge/internal/config"
	"dhcp6c-kea-bridge/internal/dhcp6c"
	"dhcp6c-kea-bridge/internal/kea"
	"dhcp6c-kea-bridge/internal/prefix"
	"dhcp6c-kea-bridge/internal/state"
)

func Reconcile(ctx context.Context, ev dhcp6c.Event, cfg config.Config, st *state.StateStore, keaClient *kea.Client) (bool, error) {
	switch ev.Reason {
	case "INFOREQ":
		prev := st.Get(ev.IFName)
		prev.LastReason = ev.Reason
		prev.LastResult = "noop-inforeq"
		st.Put(ev.IFName, prev)
		if err := st.Save(); err != nil {
			return false, err
		}
		return false, nil
	case "REQUEST", "RENEW", "REBIND", "RELEASE", "EXIT":
	default:
		return false, fmt.Errorf("unsupported reason %q", ev.Reason)
	}

	rawCfg, err := keaClient.ConfigGet(ctx)
	if err != nil {
		return false, err
	}

	current := map[string]any{}
	if err := json.Unmarshal(rawCfg, &current); err != nil {
		return false, fmt.Errorf("decode config-get arguments: %w", err)
	}

	dhcp6obj, err := ensureDhcp6(current)
	if err != nil {
		return false, err
	}

	existingSubnets := getSubnetList(dhcp6obj)
	kept, existingManaged := splitByManaged(existingSubnets, cfg.ManagedTag, ev.IFName)

	var desiredManaged []prefix.ManagedSubnet
	if ev.Reason == "REQUEST" || ev.Reason == "RENEW" || ev.Reason == "REBIND" {
		desiredManaged, err = prefix.BuildDesiredManaged(ev, cfg)
		if err != nil {
			return false, err
		}
	}

	desiredObjects, err := managedToObjects(desiredManaged, cfg.ManagedTag)
	if err != nil {
		return false, err
	}

	desiredHash := hashObjects(desiredObjects)
	currentManagedHash := hashObjects(existingManaged)
	prevState := st.Get(ev.IFName)
	delegatedStrings := toPrefixStrings(ev.Delegated)

	// Build candidate configuration and detect real config diff.
	candidate := deepCopyMap(current)
	candidateDhcp6, err := ensureDhcp6(candidate)
	if err != nil {
		return false, err
	}
	newSubnets := append([]any{}, kept...)
	newSubnets = append(newSubnets, desiredObjects...)
	candidateDhcp6["subnet6"] = newSubnets

	if jsonEqual(candidate, current) {
		prevState.LastReason = ev.Reason
		prevState.DesiredHash = desiredHash
		prevState.Delegated = delegatedStrings
		if prevState.LastResult == "" {
			prevState.LastResult = "noop"
		}
		// Distinguish between state/hash no-op and pure config no-op.
		if prevState.DesiredHash == desiredHash && slicesEqual(prevState.Delegated, delegatedStrings) && desiredHash == currentManagedHash {
			prevState.LastResult = "noop-idempotent"
		} else {
			prevState.LastResult = "noop-config-equal"
		}
		st.Put(ev.IFName, prevState)
		if err := st.Save(); err != nil {
			return false, err
		}
		return false, nil
	}

	candidateRaw, err := json.Marshal(candidate)
	if err != nil {
		return false, fmt.Errorf("marshal candidate config: %w", err)
	}

	if err := keaClient.ConfigTest(ctx, candidateRaw); err != nil {
		prevState.LastReason = ev.Reason
		prevState.LastResult = "config-test-failed"
		st.Put(ev.IFName, prevState)
		_ = st.Save()
		return false, err
	}
	if err := keaClient.ConfigSet(ctx, candidateRaw); err != nil {
		prevState.LastReason = ev.Reason
		prevState.LastResult = "config-set-failed"
		st.Put(ev.IFName, prevState)
		_ = st.Save()
		return false, err
	}

	prevState.LastReason = ev.Reason
	prevState.DesiredHash = desiredHash
	prevState.Delegated = delegatedStrings
	prevState.LastResult = "applied"
	st.Put(ev.IFName, prevState)
	if err := st.Save(); err != nil {
		return true, err
	}

	return true, nil
}

func ensureDhcp6(root map[string]any) (map[string]any, error) {
	if v, ok := root["Dhcp6"]; ok {
		m, ok := v.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("Dhcp6 is not an object")
		}
		return m, nil
	}
	if v, ok := root["dhcp6"]; ok {
		m, ok := v.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("dhcp6 is not an object")
		}
		return m, nil
	}
	m := map[string]any{}
	root["Dhcp6"] = m
	return m, nil
}

func getSubnetList(dhcp6 map[string]any) []any {
	v, ok := dhcp6["subnet6"]
	if !ok {
		return nil
	}
	list, ok := v.([]any)
	if !ok {
		return nil
	}
	return list
}

func splitByManaged(subnetList []any, tag, ifname string) (kept []any, managed []any) {
	kept = make([]any, 0, len(subnetList))
	managed = make([]any, 0)
	for _, item := range subnetList {
		m, ok := item.(map[string]any)
		if !ok {
			kept = append(kept, item)
			continue
		}
		if isManagedForInterface(m, tag, ifname) {
			managed = append(managed, m)
			continue
		}
		kept = append(kept, m)
	}
	return kept, managed
}

func isManagedForInterface(subnet map[string]any, tag, ifname string) bool {
	ctxIf := managedIfName(subnet)
	if ctxIf != "" {
		return managedTag(subnet) == tag && ctxIf == ifname
	}
	comment, _ := subnet["comment"].(string)
	prefix := tag + ":" + ifname + ":"
	return strings.Contains(comment, prefix)
}

func managedTag(subnet map[string]any) string {
	ctx, ok := subnet["user-context"].(map[string]any)
	if !ok {
		return ""
	}
	tag, _ := ctx["managed_tag"].(string)
	return tag
}

func managedIfName(subnet map[string]any) string {
	ctx, ok := subnet["user-context"].(map[string]any)
	if !ok {
		return ""
	}
	ifname, _ := ctx["managed_ifname"].(string)
	return ifname
}

func managedToObjects(in []prefix.ManagedSubnet, tag string) ([]any, error) {
	out := make([]any, 0, len(in))
	for _, s := range in {
		entry := map[string]any{
			"id":     s.SubnetID,
			"subnet": s.Subnet.String(),
			"comment": fmt.Sprintf("%s:%s:%s",
				tag, s.IFName, s.Name,
			),
			"user-context": map[string]any{
				"managed_tag":    tag,
				"managed_ifname": s.IFName,
				"managed_name":   s.Name,
			},
			"pd-pools": []any{map[string]any{
				"prefix":        s.Subnet.Addr().String(),
				"prefix-len":    s.Subnet.Bits(),
				"delegated-len": s.DelegatedLen,
			}},
		}
		if s.Interface != "" {
			entry["interface"] = s.Interface
		}
		if s.Relay != "" {
			entry["relay"] = map[string]any{"ip-addresses": []any{s.Relay}}
		}
		out = append(out, entry)
	}

	sort.Slice(out, func(i, j int) bool {
		im := out[i].(map[string]any)
		jm := out[j].(map[string]any)
		idi := toInt(im["id"])
		idj := toInt(jm["id"])
		if idi != idj {
			return idi < idj
		}
		si, _ := im["subnet"].(string)
		sj, _ := jm["subnet"].(string)
		return si < sj
	})

	return out, nil
}

func hashObjects(list []any) string {
	b, _ := json.Marshal(list)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func toPrefixStrings(prefixes []netip.Prefix) []string {
	out := make([]string, 0, len(prefixes))
	for _, p := range prefixes {
		out = append(out, p.Masked().String())
	}
	sort.Strings(out)
	return out
}

func deepCopyMap(m map[string]any) map[string]any {
	b, _ := json.Marshal(m)
	out := map[string]any{}
	_ = json.Unmarshal(b, &out)
	return out
}

func toInt(v any) int {
	switch t := v.(type) {
	case int:
		return t
	case int64:
		return int(t)
	case float64:
		return int(t)
	case json.Number:
		i, _ := t.Int64()
		return int(i)
	default:
		return 0
	}
}

func slicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func jsonEqual(a, b map[string]any) bool {
	ab, err := json.Marshal(a)
	if err != nil {
		return false
	}
	bb, err := json.Marshal(b)
	if err != nil {
		return false
	}
	return bytes.Equal(ab, bb)
}
