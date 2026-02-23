# dhcp6c-kea-bridge

`dhcp6c-kea-bridge` is a standalone Go hook binary for `dhcp6c`.
It reads `IFNAME`, `REASON`, and `PDINFO` from the environment and reconciles
managed DHCPv6 `subnet6`/`pd-pools` entries in Kea via Control Agent.

## Build

```sh
cd /Users/marek/projects/dhcp6c/contrib/dhcp6c-kea-bridge
CGO_ENABLED=0 go build -o dhcp6c-kea-bridge ./cmd/dhcp6c-kea-bridge
```

## Runtime

Environment input from `dhcp6c`:
- `IFNAME` (required)
- `REASON` (required): `REQUEST|RENEW|REBIND|RELEASE|EXIT|INFOREQ`
- `PDINFO` (optional): space-separated delegated prefixes (`ipv6/prefixlen`)

Config file path:
- `DHCP6C_KEA_BRIDGE_CONFIG` (optional)
- default: `/usr/local/etc/dhcp6c-kea-bridge.yaml`

## dhcp6c integration

In `dhcp6c.conf`:

```conf
interface ppp0 {
  send ia-pd 0;
  script "/usr/local/sbin/dhcp6c-kea-bridge";
};
```

Install a config file using `example/bridge-config.yaml` as a template.

## Reconcile behavior

- `REQUEST|RENEW|REBIND`: compute desired managed entries from `PDINFO`, then `config-get -> config-test -> config-set`.
- `RELEASE|EXIT`: remove managed entries for `IFNAME`.
- `INFOREQ`: no-op.

Scope isolation:
- Only entries tagged by `managed_tag` and `managed_ifname` in `user-context`
  (or matching tagged comment) are mutated.

State:
- Writes JSON state to `state_file` with last reason/result and desired hash.
