import { createHash, createPrivateKey, createPublicKey, sign, type KeyObject } from 'node:crypto';
import { startMessage, type StartGrant } from '../../worker/src/observer-auth';

// The issuer pins just the public half in the root mandate. Derive only
// after consuming a fresh random single-use owner grant. Neither its stored
// digest nor the worker's loopback secret is a signing credential.
export function sessionSigner(bootstrap: string): KeyObject {
  const seed = createHash('sha256').update('gelt-observer-session/v1\n').update(bootstrap).digest();
  // RFC 8410 PKCS #8 prefix for a 32-byte Ed25519 seed.
  const der = Buffer.concat([Buffer.from('302e020100300506032b657004220420', 'hex'), seed]);
  try { return createPrivateKey({ key: der, format: 'der', type: 'pkcs8' }); }
  finally { seed.fill(0); der.fill(0); }
}

export function verificationKey(signer: KeyObject) {
  const key = createPublicKey(signer).export({ format: 'jwk' });
  if (key.crv !== 'Ed25519' || !key.x) throw new Error('owner verification unavailable');
  return Buffer.from(key.x, 'base64url').toString('hex');
}

export function signStart(signer: KeyObject, grant: StartGrant) {
  return { ...grant, sig: sign(null, startMessage(grant), signer).toString('base64url') };
}
