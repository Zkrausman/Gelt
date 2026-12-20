---
type: Specification
title: Supervised BRK150 Alpaca Paper window
ticket: FLEET-495
status: synthetic
activation: false
---

# One approved day

The Linux build with `gelt_btc_paper` uses a dedicated owner directory
`~/.gelt-brk150-paper`. The owner provisions one permanent FLEET-493
inventory for one account. Preparation creates a non-reusable UTC decision
date under that directory. The SHA-256 of the exact market-run bytes binds
the account, executable digest, fixed Paper orders route, UTC start, boot
epoch, elapsed clock and absolute end. The 24 hours begin at preparation.
A restart consumes remaining time only. A different boot, reversed clock,
more than one second of wall/boot drift, loss of supervision or broken
persistence closes admission. Keep the approved operator, directory and
binary under exclusive owner control. Never delete a slot or reset inventory.

## Runtime and evidence

The foreground worker schedules one five-minute slot at a time with the
attended observer's 30-second lag and 25-second read budget. Public Alpaca
BTC/USD and ETH/USD reads carry no account credentials. A missing or stale
pair increments gap counters. The next eligible slot remains available.
The last complete pair time changes only on acceptance. The cursor commits
before work, so an interrupted slot may be lost. No replay or fabricated
sample fills the gap. The seed freezes 150 prior native daily closes before
midnight. Only a timely separate BTC close in [30s,120s) can qualify.
Missing input yields NO_DECISION. ETH has no order authority. No paid model
path exists here. The $90 local stop and $100 gross cap are unchanged.

The worker holds the permanent root lock. Legacy submission in the same
build checks that lock. Submission also excludes manual UI and one-shot
journal writers. Do not run other versions, external writers or other
clients against the account. Historical one-shot and manual holds are
neither read nor cleared. Verify fresh account identity, trading permission,
asset minimum, total and available BTC and absence of open orders. Reserve
the exact dated client ID in the durable inventory before the sole market
IOC POST. LONG from flat buys $10. CASH sells only managed BTC above the
0.000207247 owner floor. Dust, a position discrepancy or an unresolved
reservation prevents submission. Stop shares the final grant lock. It
cannot withdraw an already granted request.

The original client ID is the sole lookup key even after a lost reply,
404, Stop or expiry. Reconcile bound broker identity and economics,
terminal execution quantity, independent activity IDs, net fees, position
and open orders. A full 100-row activity page cannot prove complete
coverage and retains the hold. The inventory's provisional fee calculation
does not prove cash settlement. An unresolved IOC remains held. A cancel
acknowledgement alone releases nothing.

The manager receives READY and watchdog notifications. The worker checks
supervisor freshness independently. Shutdown logs the supervisor reason
and worker drain separately, allows 12 seconds for the worker and up to
10 seconds for a final lookup. A failed drain leaves recovery to a new
process on the same pin. The checksummed progress file is atomically
replaced. The single no-replace terminal file contains actual timestamps,
pair and gap counts, daily decision, signal digest, phase counters, lookup
count, broker status, unresolved flag and available POST and inventory
hashes. The terminal log includes the file hash. An absent hash means
unknown. Private post-outcome and cancel-outcome hold sanitized status,
code and categorical message when observed. A killed process may leave
only the intent. Later inspection never rewrites historical terminal data.

## Operator procedure after separate FLEET-467 approval

These are future owner commands. No install, enable, launch, credential
access or broker traffic is part of this engineering change. Use a verified
release and the approved account UUID. Supply the existing private
owner-only mode 0600 Paper file at `$root/paper.env` with only the two
APCA key and secret assignments. Never source it. Run on the approved
Linux user manager with session persistence already available.

```sh
go build -tags gelt_btc_paper -o /tmp/gelt-brk150-paper ./cmd/gelt-btc-paper
sha256sum /tmp/gelt-brk150-paper
bin="$HOME/.local/bin/gelt-brk150-paper"
root="$HOME/.gelt-brk150-paper"
unit=gelt-brk150-paper.service
install -Dm700 /tmp/gelt-brk150-paper "$bin"
install -Dm600 "deploy/$unit" "$HOME/.config/systemd/user/$unit"
systemctl --user daemon-reload
systemctl --user cat "$unit"
printf '%s  %s\n' "$APPROVED_BINARY_SHA256" "$bin" | sha256sum -c -
# First provisioning only. Never repeat on recovery or renewal.
"$bin" --window-init "$APPROVED_ACCOUNT_UUID"
# At the approved start, once per new UTC decision date.
"$bin" --window-prepare "$APPROVED_ACCOUNT_UUID" "$APPROVED_BINARY_SHA256"
```

Use the printed slot and approval only after comparing the private
market-run account, start, end, route and release to the authorization.
Set SLOT and APPROVAL to those verified values. The manager file contains
only these two nonsecret values. No install target or enable step exists.

```sh
printf '%s  %s\n' "$APPROVAL" "$root/$SLOT/market-run" | sha256sum -c -
(umask 077 && printf 'SLOT=%s\nAPPROVAL=%s\n' "$SLOT" "$APPROVAL" > "$root/window.env")
systemctl --user start "$unit"
pid=$(systemctl --user show "$unit" -p MainPID --value)
readlink "/proc/$pid/exe"
sha256sum "/proc/$pid/exe"
journalctl --user -u "$unit"
```

Compare the running digest to the approved digest. On mismatch or an
incident, latch Stop first. If the service is already dead, the same
controls work from a separate terminal using the approved executable.

```sh
"$bin" --window-stop "$SLOT"
systemctl --user stop "$unit"
"$bin" --window-inspect "$SLOT" "$APPROVAL" < "$root/paper.env"
# Only for the independently confirmed still-open original order after Stop.
"$bin" --window-cancel "$SLOT" "$APPROVAL" "$BROKER_UUID" < "$root/paper.env"
"$bin" --window-inspect "$SLOT" "$APPROVAL" < "$root/paper.env"
sha256sum "$root/$SLOT/terminal"
```

Never flatten or cancel other positions. Keep private journals and the
original executable for reconciliation. For rollback leave the unit
stopped, restore the previous approved unit and executable, then reload
the user manager. Never start a different release against an existing
pin. Renewal needs a distinct dated approval, the same inventory and a
new preparation. Never reuse this window's environment file for renewal.

## Completion evidence

- `cmd/gelt-btc-paper/main_linux.go`, `window_linux.go` and
  `deploy/gelt-brk150-paper.service` implement dispatch, supervision,
  scheduling, durable progress, final receipts and the user unit.
- `internal/brk150/sampling/sampling.go` and `cmd/gelt-attended/session_linux.go`
  share scheduling and bar checks. The existing running observer is untouched.
- The Paper command's `market_linux.go`, `market_response_linux.go`,
  `state_linux.go`, `window_orders_linux.go` and the inventory's
  `journal_linux.go` connect the reservation, lookup, activity scan,
  cancellation and private diagnostics.
- `window_linux_test.go` exercises command dispatch with a private test
  home, synthetic clock and broker, including process death inside POST.
  The compressed day accepts 287 pairs with one ETH gap. A second approved
  synthetic day sells 0.000207381 and leaves the exact owner floor.

Focused tagged tests passed. Static user-unit verification used a temporary
build path. The PR records repository checks and the single requested
independent review. No hosted elapsed time, service behavior, provider
responses, or real cancellation has been verified.

The single Sol review of `8885ec5` reproduced a symbol-less cash deposit
blocking otherwise complete BTC settlement. The activity scan now skips
symbol-less CSD and CSW records. The focused integrated window and renewal
tests passed with those records present. A symbol-less FILL still holds
inventory. No second independent review was requested or performed.
