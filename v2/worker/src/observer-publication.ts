import { closeSync, constants, fstatSync, lstatSync, openSync, readSync } from 'node:fs';

// Never trust a projection, claim, or drain receipt writable by the UI.
// Only the separately authenticated foreground operator owns this outbox.
// The primary group is verified private at installation.
export function readPublication(inbox: string, name: 'snapshot.json' | 'start.claimed' | 'armed') {
  const root = '/var/lib/gelt-crypto-observer-operator';
  if (inbox !== '/var/lib/gelt-crypto-observer-ui' || process.platform !== 'linux' ||
      !process.getgid || !process.getuid || !process.getuid() || !process.getgid()) throw new Error('operator unavailable');
  for (const path of ['/', '/var', '/var/lib', root]) {
    const s = lstatSync(path);
    if (!s.isDirectory() || s.uid !== 0 || (s.mode & 0o022) ||
        (path === root && ((s.mode & 0o7777) !== 0o710 || s.gid !== process.getgid()))) throw new Error('operator custody');
  }
  const path = root + '/' + name;
  const limit = name === 'snapshot.json' ? 16384 : 256;
  const fd = openSync(path, constants.O_RDONLY | constants.O_NOFOLLOW | constants.O_NONBLOCK);
  try {
    const st = fstatSync(fd, { bigint: true });
    if (!st.isFile() || st.nlink !== 1n || st.uid !== 0n || st.gid !== BigInt(process.getgid()) ||
        (st.mode & 0o7777n) !== 0o440n || st.size < 1n || st.size > limit) throw new Error('publication custody');
    const bytes = Buffer.alloc(Number(st.size) + 1);
    const length = readSync(fd, bytes, 0, bytes.length, 0);
    const current = lstatSync(path, { bigint: true });
    if (length !== Number(st.size) || st.dev !== current.dev || st.ino !== current.ino ||
        st.ctimeNs !== current.ctimeNs || st.size !== current.size) throw new Error('changed publication');
    return bytes.subarray(0, length);
  } finally { closeSync(fd); }
}
