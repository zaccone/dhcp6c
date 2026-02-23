package prefix

import (
	"fmt"
	"net/netip"
	"sort"
	"strings"

	"dhcp6c-kea-bridge/internal/config"
	"dhcp6c-kea-bridge/internal/dhcp6c"
)

type ManagedSubnet struct {
	Name         string
	IFName       string
	SubnetID     int
	Subnet       netip.Prefix
	DelegatedLen int
	Interface    string
	Relay        string
}

func BuildDesiredManaged(event dhcp6c.Event, cfg config.Config) ([]ManagedSubnet, error) {
	plan, ok := cfg.Interfaces[event.IFName]
	if !ok {
		return nil, fmt.Errorf("no interface plan for %q", event.IFName)
	}

	out := make([]ManagedSubnet, 0, len(plan.Pools))
	var generated []netip.Prefix
	for _, p := range plan.Pools {
		if p.DelegatedPrefixIndex < 0 || p.DelegatedPrefixIndex >= len(event.Delegated) {
			return nil, fmt.Errorf("pool %q uses delegated_prefix_index %d but only %d delegated prefixes available", p.Name, p.DelegatedPrefixIndex, len(event.Delegated))
		}
		base := event.Delegated[p.DelegatedPrefixIndex]
		if p.ChildPrefixLen < base.Bits() {
			return nil, fmt.Errorf("pool %q child_prefix_len %d shorter than delegated prefix %s", p.Name, p.ChildPrefixLen, base)
		}

		child, err := carvePrefix(base, p.ChildPrefixLen, p.ChildIndex)
		if err != nil {
			return nil, fmt.Errorf("pool %q: %w", p.Name, err)
		}

		for _, existing := range generated {
			if prefixesOverlap(existing, child) {
				return nil, fmt.Errorf("overlapping generated prefixes: %s and %s", existing, child)
			}
		}
		generated = append(generated, child)

		delegLen := p.DelegatedLen
		if delegLen == 0 {
			delegLen = 64
		}
		if delegLen < child.Bits() || delegLen > 128 {
			return nil, fmt.Errorf("pool %q delegated_len %d invalid for child prefix %s", p.Name, delegLen, child)
		}

		out = append(out, ManagedSubnet{
			Name:         p.Name,
			IFName:       event.IFName,
			SubnetID:     p.SubnetID,
			Subnet:       child,
			DelegatedLen: delegLen,
			Interface:    p.Interface,
			Relay:        p.Relay,
		})
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].SubnetID != out[j].SubnetID {
			return out[i].SubnetID < out[j].SubnetID
		}
		return strings.Compare(out[i].Name, out[j].Name) < 0
	})

	return out, nil
}

func carvePrefix(parent netip.Prefix, childLen int, childIndex uint64) (netip.Prefix, error) {
	parent = parent.Masked()
	pbits := parent.Bits()
	if childLen < pbits || childLen > 128 {
		return netip.Prefix{}, fmt.Errorf("child prefix length %d out of range", childLen)
	}
	width := childLen - pbits
	if width < 64 && childIndex >= (1<<width) {
		return netip.Prefix{}, fmt.Errorf("child index %d out of range for %d-bit space", childIndex, width)
	}

	addr := parent.Addr()
	if !addr.Is6() {
		return netip.Prefix{}, fmt.Errorf("only IPv6 prefixes supported")
	}
	bytes := addr.As16()

	for i := 0; i < width; i++ {
		bitPos := pbits + i
		byteIdx := bitPos / 8
		bitMask := byte(1 << (7 - (bitPos % 8)))
		shift := width - 1 - i
		var bit uint64
		if shift >= 64 {
			bit = 0
		} else {
			bit = (childIndex >> shift) & 1
		}
		if bit == 1 {
			bytes[byteIdx] |= bitMask
		} else {
			bytes[byteIdx] &^= bitMask
		}
	}

	for i := childLen; i < 128; i++ {
		byteIdx := i / 8
		bitMask := byte(1 << (7 - (i % 8)))
		bytes[byteIdx] &^= bitMask
	}

	childAddr := netip.AddrFrom16(bytes)
	return netip.PrefixFrom(childAddr, childLen).Masked(), nil
}

func prefixesOverlap(a, b netip.Prefix) bool {
	a = a.Masked()
	b = b.Masked()
	short := a
	long := b
	if b.Bits() < a.Bits() {
		short = b
		long = a
	}
	longMasked := netip.PrefixFrom(long.Addr(), short.Bits()).Masked()
	return longMasked.Addr() == short.Addr()
}
