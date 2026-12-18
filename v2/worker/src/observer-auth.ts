import { createHmac } from 'node:crypto';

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
