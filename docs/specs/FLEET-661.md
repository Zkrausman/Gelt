---
ticket: FLEET-661
base: a569934cd141f6ad15031ba02a1a679c5a74a91c
scope: repository templates, daily shadow manifests and offline verification
tier3_locked: true
reserved_btc: "0.000207247"
paid_llm_usd: "0"
activation: false
---

# Private daily shadow clock

## Template contract

All three services under `ops/fleet/systemd/` run in
`%h/.local/state/gelt-shadow` with an empty application environment,
0077 umask, NoNewPrivileges, PrivateTmp and strict system protection.
The owner reported four incompatible directives on this host. The templates
omit CapabilityBoundingSet, PrivateDevices, ProtectHome and ReadWritePaths.
They request private mode 0700 StateDirectory leaves for tape and state
respectively. The collector uses the shell's quoted absolute working
directory for its output. Cobalt has no declared writable leaf and binds
127.0.0.1:8090. Forward keeps PrivateNetwork and AF_UNIX only.

The unchanged persistent timer requests collection at 00:05 UTC.
A successful collection queues one finite forward invocation. Cobalt
serves the last published generation. A running console cannot establish
that yesterday's close was processed. No streaming or uptime guarantee
follows from a persistent daily timer.

## Offline verification

`ops/fleet/healthcheck.py` pins all four files by SHA-256, including the
unchanged timer. `ops/fleet/test_healthcheck_edges.py` and
`ops/fleet/test_fleet_ops.sh` exercise bad bytes, omitted directives,
the shell output path, network restrictions, disposable systemd syntax
verification and the real CLI with invented bars.

```bash
flock /tmp/zack-gelt-heavy-tests.lock bash ops/fleet/test_fleet_ops.sh
python3 -B -m unittest ops/fleet/test_healthcheck_edges.py
python3 -IS ops/fleet/healthcheck.py --templates ops/fleet/systemd
sha256sum ops/fleet/systemd/* cmd/gelt-shadow-fleet/manifests/daily/*.json
```

The five legacy v3 examples are replay inputs. The forward registry requires
a supported schema. Only `cmd/gelt-shadow-fleet/manifests/daily/btc-daily.json`
and `eth-daily.json` are staged. These v4 daily momentum examples model
25 bps fees and 5 bps slippage. They have no qualification or promotion
authority. The venue field names the existing rules schema's venue.
It configures no account or provider client.

On a disposable local build the forward scan rejected the five v3 files.
Both v4 sleeves processed six invented daily closes across a six-symbol
tape. Restart returned byte-identical console output. Extending a three-day
prefix to six also matched the uninterrupted console, fleet export,
snapshot and routes byte for byte. The resulting shadow-root check passed
all four probes. The nine health tests and isolated unit syntax check
passed. A stub verified the absolute tape argument under a home path with
spaces. No collector or listener ran.

| Staged file | SHA-256 |
| --- | --- |
| gelt-shadow-cobalt.service | 37580ac81f468a07505520384e1caedf9196862d340d6d66b77b95a9b60fc0dd |
| gelt-shadow-collect.service | 10ecd0c9e0d31cd7bedba20484d90041f204a1722c226935356c8b2dcd7a9b7d |
| gelt-shadow-collect.timer | 086a5d4d5d49e91ede8dde17310cf67c176177b6f747cd815205a1bfab7d5baa |
| gelt-shadow-forward.service | dd83f60ec771781e69a962e5099dffb125895ca6405a68ff650e459ee66782e0 |
| btc-daily.json | c9a1ffa238e76ac9f4d6b59820a7e8e868d3c73f6367e3225330e79b01691baa |
| eth-daily.json | 21731586a7b0016b112c242c9d52ef32fc55897a5f4bc4f31bc241a2613fa3c6 |

## Separate owner actions after merge

These commands are documentation only. Obtain authorization for the exact
revision, executable, user, paths, public collection and rollback first.
Use the [runbook](../runbooks/autonomous-fleet-ops.md) prerequisites.
Require an existing private, link-free state base outside any checkout,
the default user StateDirectory location, no competing units or drop-ins,
no credentials and free loopback port 8090. Confirm the fixed UTC start
and all six products before staging. Stop on any conflict or error.

From the reviewed root in Bash, supply the reviewed binary path in
`REVIEWED_BINARY`, its approved SHA-256 in `BINARY_SHA256` and the
approved opening midnight in `START_UTC`. Use a new root only.

```bash
(
  set -euo pipefail
  umask 077
  base="$HOME/.local/state"
  root="$base/gelt-shadow"
  test "$(realpath -e "$base")" = "$base"
  test "${XDG_STATE_HOME:-$base}" = "$base"
  test -O "$base"
  test -n "${START_UTC:?}"
  test "$(date -u -d "$START_UTC" +%FT00:00:00Z)" = "$START_UTC"
  mkdir -m 0700 "$root"
  mkdir -m 0700 "$root"/{manifests,units,state,tape}
  install -m 0700 "${REVIEWED_BINARY:?}" "$root/gelt-shadow-fleet"
  printf '%s  %s\n' "${BINARY_SHA256:?}" "$root/gelt-shadow-fleet" | sha256sum -c -
  install -m 0600 cmd/gelt-shadow-fleet/manifests/daily/{btc,eth}-daily.json "$root/manifests/"
  install -m 0600 ops/fleet/systemd/gelt-shadow-{collect.service,collect.timer,forward.service,cobalt.service} "$root/units/"
  printf '%s\n' "$START_UTC" > "$root/start.utc"
  python3 -IS ops/fleet/healthcheck.py --templates "$root/units"
  sha256sum "$root"/{manifests,units}/*
)
```

Compare every digest with the reviewed files. After separate installation
approval, inspect the linked configuration and effective sandbox. Stop if
the host cannot enforce isolation or grant the two intended writes.
Do not relax system settings.

```bash
d="$HOME/.local/state/gelt-shadow/units"
python3 -IS ops/fleet/healthcheck.py --templates "$d" &&
  systemctl --user link "$d"/gelt-shadow-{collect.service,collect.timer,forward.service,cobalt.service} &&
  systemctl --user daemon-reload &&
  systemctl --user cat gelt-shadow-{collect.service,collect.timer,forward.service,cobalt.service}
```

Only after launch approval and after 00:05 UTC, request the first public
collection. Wait for its queued forward job before checking results.

```bash
systemctl --user start gelt-shadow-collect.service
```

```bash
systemctl --user show -p Result -p ExecMainStatus -p ExecMainExitTimestamp gelt-shadow-{collect,forward}.service
python3 -IS ops/fleet/healthcheck.py --shadow-root "$HOME/.local/state/gelt-shadow"
```

Require both fresh successful exits, healthy inputs and exactly btc-daily
and eth-daily. After owner acceptance start the timer and console. Follow
the runbook for local inspection and manager restart handling.

```bash
systemctl --user start gelt-shadow-collect.timer gelt-shadow-cobalt.service &&
  systemctl --user is-active gelt-shadow-collect.timer &&
  systemctl --user is-active gelt-shadow-cobalt.service
```

For rollback stop the clock first. Preserve all state and verify no queued
jobs, active units or listener remain. Investigate any failed stop.

```bash
systemctl --user stop gelt-shadow-collect.timer
systemctl --user stop gelt-shadow-collect.service
systemctl --user stop gelt-shadow-forward.service gelt-shadow-cobalt.service
systemctl --user show -p ActiveState -p SubState -p Result gelt-shadow-{collect.timer,collect.service,forward.service,cobalt.service}
```

No host installation, activation, manager mutation, real collection,
broker access, account operations or sandbox probing occurs in this PR.
The owner-reported host findings were not independently retested.
