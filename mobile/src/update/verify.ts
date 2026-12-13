// SHA256SUMS signature and checksum checks for the in-app update, held to the
// same rules as the Go package internal/ghrelease (VerifySums, ParseSums). Both
// are tested against internal/ghrelease/testdata/sums-vectors.json.
import * as ed from '@noble/ed25519';
import { sha512 } from '@noble/hashes/sha2.js';

import { decodeBase64 } from './base64';

// noble-ed25519 v3 needs SHA-512 supplied. Hermes has no crypto.subtle, so the
// async variant is backed by the same synchronous implementation. Only ed.sign
// in tests uses these; verifySumsSignature hashes with sha512 directly.
ed.hashes.sha512 = sha512;
ed.hashes.sha512Async = (message: Uint8Array) => Promise.resolve(sha512(message));

export type VerifyFailure = 'no_key' | 'bad_signature' | 'not_listed' | 'checksum';

export class UpdateVerifyError extends Error {
  readonly reason: VerifyFailure;

  constructor(reason: VerifyFailure) {
    super(`update verification failed: ${reason}`);
    this.name = 'UpdateVerifyError';
    this.reason = reason;
  }
}

const KEY_SIZE = 32;
const SIGNATURE_SIZE = 64;
/** base64 length of a 64-byte signature. */
const SIGNATURE_FILE_LENGTH = 88;
/** Order of the Ed25519 base point (L). */
const ORDER = ed.Point.CURVE().n;

function publicKey(base64: string): Uint8Array {
  let key: Uint8Array;
  try {
    key = decodeBase64(base64);
  } catch {
    throw new UpdateVerifyError('no_key');
  }
  // 32 zero bytes is the placeholder before the maintainer generates the key.
  if (key.length !== KEY_SIZE || key.every((b) => b === 0)) throw new UpdateVerifyError('no_key');
  return key;
}

function numberLE(bytes: Uint8Array): bigint {
  let n = 0n;
  for (let i = bytes.length - 1; i >= 0; i--) n = (n << 8n) | BigInt(bytes[i]);
  return n;
}

function concat(...parts: Uint8Array[]): Uint8Array {
  const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
  let o = 0;
  for (const p of parts) {
    out.set(p, o);
    o += p.length;
  }
  return out;
}

function equalBytes(a: Uint8Array, b: Uint8Array): boolean {
  if (a.length !== b.length) return false;
  let diff = 0;
  for (let i = 0; i < a.length; i++) diff |= a[i] ^ b[i];
  return diff === 0;
}

/**
 * Ed25519 verification with exactly the rules of Go's crypto/ed25519.Verify:
 * the public key is decoded leniently (as edwards25519.Point.SetBytes does),
 * S must be canonical (S < L), and the check is cofactorless: the encoding of
 * [S]B - [k]A must equal the R bytes of the signature. noble's own verify is
 * cofactored even with { zip215: false }, so it accepts signatures whose R has
 * a small-order component that Go rejects (see sums-vectors.json).
 */
function verifyLikeGo(key: Uint8Array, message: Uint8Array, signature: Uint8Array): boolean {
  let a: ed.Point;
  try {
    a = ed.Point.fromBytes(key, true);
  } catch {
    return false;
  }
  const r = signature.subarray(0, 32);
  const s = numberLE(signature.subarray(32, SIGNATURE_SIZE));
  if (s >= ORDER) return false;
  const k = numberLE(sha512(concat(r, key, message))) % ORDER;
  const check = ed.Point.BASE.multiply(s, false).subtract(a.multiply(k, false));
  return equalBytes(check.toBytes(), r);
}

/**
 * Checks SHA256SUMS.sig over the exact bytes of SHA256SUMS, like Go's
 * ghrelease.VerifySums: the file must be one standard-base64 signature of
 * exactly 88 characters, optionally followed by a single "\n". Anything else
 * (other whitespace, CRLF, embedded line breaks, url-safe characters,
 * non-canonical padding) is bad_signature. While no real key is embedded (the
 * all-zero placeholder), or the key is malformed, the result is always no_key.
 *
 * A valid signature only proves that the release key signed this SHA256SUMS at
 * some point. Callers must look up a versioned asset name whose version comes
 * from the GitHub API, never from a mirror, so a replayed older SHA256SUMS
 * cannot list the requested file.
 */
export function verifySumsSignature(sums: Uint8Array, signatureFile: string, publicKeyBase64: string): void {
  const key = publicKey(publicKeyBase64);
  const text = signatureFile.endsWith('\n') ? signatureFile.slice(0, -1) : signatureFile;
  if (text.length !== SIGNATURE_FILE_LENGTH) throw new UpdateVerifyError('bad_signature');
  let signature: Uint8Array;
  try {
    signature = decodeBase64(text);
  } catch {
    throw new UpdateVerifyError('bad_signature');
  }
  if (signature.length !== SIGNATURE_SIZE) throw new UpdateVerifyError('bad_signature');
  let ok = false;
  try {
    ok = verifyLikeGo(key, sums, signature);
  } catch {
    ok = false;
  }
  if (!ok) throw new UpdateVerifyError('bad_signature');
}

/**
 * The text of a downloaded SHA256SUMS or SHA256SUMS.sig, one character per
 * byte. Go's ParseSums and VerifySums work on the raw bytes, so nothing may be
 * dropped or merged here: a UTF-8 decoder would strip a leading byte order
 * mark (TextDecoder does by default) and turn multi-byte sequences into one
 * character, making a file Go refuses pass the length and line checks (review
 * M3). Every byte outside ASCII stays a character that no rule accepts.
 */
export function decodeReleaseText(bytes: Uint8Array): string {
  let out = '';
  // The files are small (MAX_SUMS_BYTES); chunks keep the argument lists short.
  for (let i = 0; i < bytes.length; i += 4096) {
    out += String.fromCharCode(...bytes.subarray(i, i + 4096));
  }
  return out;
}

const MAX_NAME_LENGTH = 255;
const HEX_LENGTH = 64;
const LOWER_HEX = /^[0-9a-f]{64}$/;

/**
 * The SHA256SUMS name rule of Go's ghrelease (validName): 1-255 characters,
 * starting with a letter or digit, using only ASCII letters, digits, '.', '_',
 * '-' and '+', and never containing "..". The release query applies it to asset
 * names too, like Go.
 */
export function isValidAssetName(name: string): boolean {
  return name.length <= MAX_NAME_LENGTH && !name.includes('..') && /^[A-Za-z0-9][A-Za-z0-9._+-]*$/.test(name);
}

function parseSumsLine(line: string): [hash: string, name: string] | null {
  if (line.length <= HEX_LENGTH + 2 || line.slice(HEX_LENGTH, HEX_LENGTH + 2) !== '  ') return null;
  const hash = line.slice(0, HEX_LENGTH);
  const name = line.slice(HEX_LENGTH + 2);
  if (!LOWER_HEX.test(hash) || !isValidAssetName(name)) return null;
  return [hash, name];
}

/**
 * Parses SHA256SUMS lines of the exact form "<64 lowercase hex>  <name>" (two
 * spaces, as sha256sum and GoReleaser write them) into file name -> digest,
 * like Go's ghrelease.ParseSums. Every other line is skipped (uppercase hex,
 * the " *" binary marker, tabs, extra spaces and CRLF included), names must
 * pass isValidAssetName, and a name listed more than once is dropped entirely.
 */
export function parseSums(text: string): Map<string, string> {
  const out = new Map<string, string>();
  const duplicate = new Set<string>();
  for (const line of text.split('\n')) {
    const parsed = parseSumsLine(line);
    if (parsed === null) continue;
    const [hash, name] = parsed;
    if (out.has(name) || duplicate.has(name)) {
      out.delete(name);
      duplicate.add(name);
      continue;
    }
    out.set(name, hash);
  }
  return out;
}

export function expectedSha256(sums: Map<string, string>, fileName: string): string {
  const hex = sums.get(fileName);
  if (hex === undefined) throw new UpdateVerifyError('not_listed');
  return hex;
}

/** expectedHex is a digest from parseSums (64 lowercase hex characters). */
export function assertSha256(actualHex: string, expectedHex: string): void {
  if (!LOWER_HEX.test(expectedHex) || actualHex.toLowerCase() !== expectedHex) {
    throw new UpdateVerifyError('checksum');
  }
}
