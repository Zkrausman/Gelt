import { createHmac, createPublicKey, verify } from 'node:crypto';
import { z } from 'zod';
import { START_CUTOFF, validWindow, windowFields } from './observer-contract.js';

const instant = z.number().int().safe().positive();
export const signedStart = z.object({ ...windowFields, issued: instant, expires: instant,
  sig: z.string().regex(/^[A-Za-z0-9_-]{86}$/) }).strict();
export type SignedStart = z.infer<typeof signedStart>;
export type StartGrant = Omit<SignedStart, 'sig'>;

export function startMessage({ run, from, until, issued, expires }: StartGrant) {
  return Buffer.from('gelt-observer-start/v1\n' + JSON.stringify({ run, from, until, issued, expires }));
}

export function verifyStart(v: SignedStart, signer: string) {
  if (!/^[a-f0-9]{64}$/.test(signer) || /^0+$/.test(signer) || !validWindow(v) ||
      v.issued < v.from || v.expires <= v.issued || v.expires > v.issued + 5000 ||
      v.expires > v.from + START_CUTOFF) throw new Error('invalid start');
  const key = createPublicKey({ format: 'jwk', key: { kty: 'OKP', crv: 'Ed25519',
    x: Buffer.from(signer, 'hex').toString('base64url') } });
  const bytes = Buffer.from(v.sig, 'base64url');
  if (bytes.toString('base64url') !== v.sig || !verify(null, startMessage(v), key, bytes)) throw new Error('invalid signature');
  return v;
}

// The loopback port can outlive its worker. Never send the private service
// secret or browser cookie to a replacement listener. Bind both directions
// to one challenge, operation and short owner-authorized expiry.
export function observerRequest(secret: string, path: string, challenge: string, expiry: string, body: string) {
  const message = JSON.stringify(['observer-request/v1', path, challenge, expiry, body]);
  return 'Observer ' + createHmac('sha256', secret).update(message).digest('base64url');
}

export function observerReply(secret: string, request: string, body: string) {
  const message = JSON.stringify(['observer-reply/v1', request, body]);
  return createHmac('sha256', secret).update(message).digest('base64url');
}
