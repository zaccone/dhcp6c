package config

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
)

const (
	DefaultConfigPath = "/usr/local/etc/dhcp6c-kea-bridge.yaml"
)

type Config struct {
	Kea        KeaConfig                `json:"kea"`
	ManagedTag string                   `json:"managed_tag"`
	StateFile  string                   `json:"state_file"`
	Interfaces map[string]InterfacePlan `json:"interfaces"`
}

type KeaConfig struct {
	URL            string `json:"url"`
	Service        string `json:"service"`
	TimeoutSeconds int    `json:"timeout_seconds"`
}

type InterfacePlan struct {
	Pools []PoolPlan `json:"pools"`
}

type PoolPlan struct {
	Name                 string `json:"name"`
	SubnetID             int    `json:"subnet_id"`
	DelegatedPrefixIndex int    `json:"delegated_prefix_index"`
	ChildPrefixLen       int    `json:"child_prefix_len"`
	ChildIndex           uint64 `json:"child_index"`
	DelegatedLen         int    `json:"delegated_len"`
	Interface            string `json:"interface,omitempty"`
	Relay                string `json:"relay,omitempty"`
}

func Load(path string) (Config, error) {
	if path == "" {
		path = DefaultConfigPath
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config: %w", err)
	}

	var cfg Config
	if err := json.Unmarshal(b, &cfg); err == nil {
		if err := cfg.validate(); err != nil {
			return Config{}, err
		}
		return cfg, nil
	}

	cfg, err = parseYAMLSubset(string(b))
	if err != nil {
		return Config{}, err
	}
	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c *Config) validate() error {
	if c.Kea.URL == "" {
		return fmt.Errorf("kea.url is required")
	}
	if c.Kea.Service == "" {
		c.Kea.Service = "dhcp6"
	}
	if c.Kea.TimeoutSeconds <= 0 {
		c.Kea.TimeoutSeconds = 10
	}
	if c.ManagedTag == "" {
		return fmt.Errorf("managed_tag is required")
	}
	if c.StateFile == "" {
		return fmt.Errorf("state_file is required")
	}
	if len(c.Interfaces) == 0 {
		return fmt.Errorf("interfaces must contain at least one interface plan")
	}
	for ifname, plan := range c.Interfaces {
		if len(plan.Pools) == 0 {
			return fmt.Errorf("interface %q has no pools", ifname)
		}
		seenSubnet := map[int]struct{}{}
		for i, p := range plan.Pools {
			if p.Name == "" {
				return fmt.Errorf("interface %q pool %d: name is required", ifname, i)
			}
			if p.SubnetID <= 0 {
				return fmt.Errorf("interface %q pool %q: subnet_id must be > 0", ifname, p.Name)
			}
			if _, ok := seenSubnet[p.SubnetID]; ok {
				return fmt.Errorf("interface %q: duplicated subnet_id %d", ifname, p.SubnetID)
			}
			seenSubnet[p.SubnetID] = struct{}{}
			if p.ChildPrefixLen <= 0 || p.ChildPrefixLen > 128 {
				return fmt.Errorf("interface %q pool %q: child_prefix_len out of range", ifname, p.Name)
			}
			if p.DelegatedLen == 0 {
				c.Interfaces[ifname].Pools[i].DelegatedLen = 64
			}
		}
	}
	return nil
}

func parseYAMLSubset(raw string) (Config, error) {
	cfg := Config{
		Interfaces: map[string]InterfacePlan{},
	}

	lines := strings.Split(raw, "\n")
	section := ""
	currentIface := ""
	inPools := false
	poolIdx := -1

	for lineNo, line := range lines {
		line = strings.TrimRight(line, "\r\t ")
		if idx := strings.Index(line, "#"); idx >= 0 {
			line = strings.TrimRight(line[:idx], " ")
		}
		if strings.TrimSpace(line) == "" {
			continue
		}

		indent := leadingSpaces(line)
		trimmed := strings.TrimSpace(line)

		switch {
		case indent == 0:
			section = ""
			inPools = false
			poolIdx = -1
			currentIface = ""
			k, v, ok := splitKV(trimmed)
			if !ok {
				return Config{}, fmt.Errorf("line %d: invalid top-level yaml", lineNo+1)
			}
			switch k {
			case "kea":
				if v != "" {
					return Config{}, fmt.Errorf("line %d: kea must be a map", lineNo+1)
				}
				section = "kea"
			case "interfaces":
				if v != "" {
					return Config{}, fmt.Errorf("line %d: interfaces must be a map", lineNo+1)
				}
				section = "interfaces"
			case "managed_tag":
				cfg.ManagedTag = parseScalar(v)
			case "state_file":
				cfg.StateFile = parseScalar(v)
			default:
				return Config{}, fmt.Errorf("line %d: unknown top-level key %q", lineNo+1, k)
			}
		case indent == 2 && section == "kea":
			k, v, ok := splitKV(trimmed)
			if !ok {
				return Config{}, fmt.Errorf("line %d: invalid kea entry", lineNo+1)
			}
			switch k {
			case "url":
				cfg.Kea.URL = parseScalar(v)
			case "service":
				cfg.Kea.Service = parseScalar(v)
			case "timeout_seconds":
				n, err := strconv.Atoi(parseScalar(v))
				if err != nil {
					return Config{}, fmt.Errorf("line %d: invalid timeout_seconds", lineNo+1)
				}
				cfg.Kea.TimeoutSeconds = n
			default:
				return Config{}, fmt.Errorf("line %d: unknown kea key %q", lineNo+1, k)
			}
		case indent == 2 && section == "interfaces":
			if !strings.HasSuffix(trimmed, ":") {
				return Config{}, fmt.Errorf("line %d: expected interface name", lineNo+1)
			}
			currentIface = strings.TrimSuffix(trimmed, ":")
			cfg.Interfaces[currentIface] = InterfacePlan{}
			inPools = false
			poolIdx = -1
		case indent == 4 && section == "interfaces" && currentIface != "":
			if trimmed == "pools:" {
				inPools = true
				poolIdx = -1
				continue
			}
			return Config{}, fmt.Errorf("line %d: unknown interface key %q", lineNo+1, trimmed)
		case indent == 6 && section == "interfaces" && currentIface != "" && inPools:
			if !strings.HasPrefix(trimmed, "-") {
				return Config{}, fmt.Errorf("line %d: expected list item in pools", lineNo+1)
			}
			item := strings.TrimSpace(strings.TrimPrefix(trimmed, "-"))
			plan := cfg.Interfaces[currentIface]
			plan.Pools = append(plan.Pools, PoolPlan{DelegatedLen: 64})
			cfg.Interfaces[currentIface] = plan
			poolIdx = len(plan.Pools) - 1
			if item != "" {
				k, v, ok := splitKV(item)
				if !ok {
					return Config{}, fmt.Errorf("line %d: invalid pool inline key/value", lineNo+1)
				}
				if err := assignPoolField(&cfg.Interfaces[currentIface].Pools[poolIdx], k, v); err != nil {
					return Config{}, fmt.Errorf("line %d: %w", lineNo+1, err)
				}
			}
		case indent >= 8 && section == "interfaces" && currentIface != "" && inPools && poolIdx >= 0:
			k, v, ok := splitKV(trimmed)
			if !ok {
				return Config{}, fmt.Errorf("line %d: invalid pool field", lineNo+1)
			}
			if err := assignPoolField(&cfg.Interfaces[currentIface].Pools[poolIdx], k, v); err != nil {
				return Config{}, fmt.Errorf("line %d: %w", lineNo+1, err)
			}
		default:
			return Config{}, fmt.Errorf("line %d: unsupported yaml structure", lineNo+1)
		}
	}

	return cfg, nil
}

func assignPoolField(p *PoolPlan, key, raw string) error {
	v := parseScalar(raw)
	switch key {
	case "name":
		p.Name = v
	case "subnet_id":
		n, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("invalid subnet_id")
		}
		p.SubnetID = n
	case "delegated_prefix_index":
		n, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("invalid delegated_prefix_index")
		}
		p.DelegatedPrefixIndex = n
	case "child_prefix_len":
		n, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("invalid child_prefix_len")
		}
		p.ChildPrefixLen = n
	case "child_index":
		n, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			return fmt.Errorf("invalid child_index")
		}
		p.ChildIndex = n
	case "delegated_len":
		n, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("invalid delegated_len")
		}
		p.DelegatedLen = n
	case "interface":
		p.Interface = v
	case "relay":
		p.Relay = v
	default:
		return fmt.Errorf("unknown pool key %q", key)
	}
	return nil
}

func splitKV(s string) (key, val string, ok bool) {
	idx := strings.Index(s, ":")
	if idx <= 0 {
		return "", "", false
	}
	key = strings.TrimSpace(s[:idx])
	val = strings.TrimSpace(s[idx+1:])
	return key, val, true
}

func parseScalar(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, `"`)
	s = strings.Trim(s, `'`)
	return s
}

func leadingSpaces(s string) int {
	n := 0
	for _, ch := range s {
		if ch != ' ' {
			break
		}
		n++
	}
	return n
}
