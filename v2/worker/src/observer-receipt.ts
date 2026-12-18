import { createHash } from 'node:crypto';
import { z } from 'zod';
import { MAX_AGE, samples, SLOT, SLOTS, START_LEAD, TRIGGER_OFFSET, validSamples, type WindowSpec } from './observer-contract.js';

export const RELEASE = '5e96c67dc76974c9d6561a004f62462a6df6eef7';
export const AUTHORITY = 'FLEET-467/supervised-read-only';

// The trusted operator exports these from ONE idle, read-only transaction.
// The cursor is Unix seconds. Preserve the Go json.Number price lexemes.
const projection = z.object({
  observations: z.number().int().nonnegative().max(SLOTS),
  slots: z.array(z.number().int().safe().positive()).max(SLOTS),
  lastSlot: z.number().int().safe().nonnegative(),
  lastHash: z.string().regex(/^[a-f0-9]{64}$/).nullable(),
  receipt: z.string().max(2048).nullable(),
}).strict();
const instant = z.string().regex(/^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d{0,8}[1-9])?Z$/);
const row = z.object({
  known_local_microusd: z.number().int().safe().nonnegative(),
  incremental_spend_microusd: z.literal(0), external_exposure: z.literal('unknown'),
  revision: z.literal(RELEASE), slot_end_utc: instant, started_utc: instant, paper_flat_utc: instant,
  btc_received_utc: instant, eth_received_utc: instant, collected_utc: instant, admitted_utc: instant,
}).strict();

function nanos(value: string) {
  const whole = value.slice(0, 19) + 'Z';
  const millis = Date.parse(whole);
  if (new Date(millis).toISOString() !== whole.replace('Z', '.000Z')) throw new Error('invalid instant');
  return BigInt(millis) * 1_000_000n + BigInt(value.slice(20, -1).padEnd(9, '0'));
}

export function acceptedPair(input: unknown, w: WindowSpec, asOf: number, knownLocal: number) {
  try {
    const { slots, observations: count, lastSlot, lastHash, receipt } = projection.parse(input);
    if (count !== slots.length || (slots.at(-1) ?? 0) !== lastSlot) return null;
    if (!count) return receipt === null && lastHash === null ? { count, latest: null } : null;
    if (slots.some((slot, i) => slot * 1000 % SLOT || slot * 1000 < w.from + START_LEAD ||
        slot * 1000 >= w.until || (i && slots[i - 1] >= slot))) return null;
    if (!receipt || createHash('sha256').update(receipt).digest('hex') !== lastHash) return null;
    const prices = /,"btc_usd":([0-9.]{1,32}),"eth_usd":([0-9.]{1,32})}$/.exec(receipt);
    if (!prices) return null;
    const header = receipt.slice(0, prices.index) + '}';
    const r = row.parse(JSON.parse(header));
    if (JSON.stringify(r) !== header || r.known_local_microusd !== knownLocal) return null;
    const times = [r.slot_end_utc, r.started_utc, r.paper_flat_utc, r.btc_received_utc,
      r.eth_received_utc, r.collected_utc, r.admitted_utc].map(nanos);
    const [slot, started, , btc, eth, , admitted] = times;
    if (times.some((t, i) => i && t < times[i - 1]) || slot !== BigInt(lastSlot) * 1_000_000_000n ||
        started < slot + BigInt(TRIGGER_OFFSET) * 1_000_000n || admitted - started > 80_000_000_000n ||
        admitted - slot > BigInt(MAX_AGE) * 1_000_000n || admitted > BigInt(asOf) * 1_000_000n) return null;
    const ms = (t: bigint) => Number(t / 1_000_000n);
    const result = samples.parse({ count, latest: { slot: ms(slot), admitted: ms(admitted),
      btc: { close: prices[1], received: ms(btc) }, eth: { close: prices[2], received: ms(eth) } } });
    return validSamples(result, w, asOf) ? result : null;
  } catch { return null; }
}
