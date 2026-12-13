import * as ed from '@noble/ed25519';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

import { meta } from '@/config/meta';

import { decodeBase64, toHex } from '../base64';
import {
  assertSha256,
  decodeReleaseText,
  expectedSha256,
  isValidAssetName,
  parseSums,
  UpdateVerifyError,
  verifySumsSignature,
} from '../verify';

// Importing ../verify configures noble's SHA-512, so the sync API works here.

interface SumsVectors {
  parse: { name: string; sums: string; want: Record<string, string> }[];
  signature: { name: string; key: string; sums: string; sig: string; want: 'ok' | 'bad_signature' | 'no_key' }[];
}

// mobile/src/update/__tests__ -> repository root
const REPO = join(__dirname, '..', '..', '..', '..');
// Shared with internal/ghrelease (TestParseSumsSharedVectors, TestVerifySumsSharedVectors).
const vectors: SumsVectors = JSON.parse(
  readFileSync(join(REPO, 'internal', 'ghrelease', 'testdata', 'sums-vectors.json'), 'utf8'),
);

// A throwaway key made in this test; it never signs anything outside it.
const SEED = Uint8Array.from({ length: 32 }, (_, i) => i + 1);
const PUBLIC_KEY = Buffer.from(ed.getPublicKey(SEED)).toString('base64');
const ZERO_KEY = 'AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=';

const SUMS_TEXT =
  'a'.repeat(64) + '  ovp-hub_1.2.0_linux_amd64.tar.gz\n' + 'b'.repeat(64) + '  OmniViewPlus_1.2.0_android.apk\n';
const SUMS = new TextEncoder().encode(SUMS_TEXT);

function signatureFile(message: Uint8Array): string {
  return `${Buffer.from(ed.sign(message, SEED)).toString('base64')}\n`;
}

function reasonOf(fn: () => void): string | null {
  try {
    fn();
    return null;
  } catch (e) {
    return e instanceof UpdateVerifyError ? e.reason : `unexpected: ${String(e)}`;
  }
}

describe('base64', () => {
  it('decodes standard base64 with and without padding', () => {
    expect(toHex(decodeBase64(''))).toBe('');
    expect(toHex(decodeBase64('AAEC'))).toBe('000102');
    expect(toHex(decodeBase64('AAE='))).toBe('0001');
    expect(toHex(decodeBase64('AA=='))).toBe('00');
    expect(toHex(decodeBase64('+/+/'))).toBe('fbffbf');
    expect(decodeBase64(PUBLIC_KEY)).toHaveLength(32);
  });

  it.each([
    ['too short', 'A'],
    ['missing padding', 'AAE'],
    ['character outside the alphabet', 'AA*='],
    ['url-safe alphabet', '-_-_'],
    ['padding in the middle', 'AA=AAAAA'],
    ['only padding', '===='],
    ['three padding characters', 'A==='],
    ['leading space', ' AAEC'],
    ['trailing newline', 'AAEC\n'],
    ['embedded newline', 'AA\nEC'],
    ['non-zero padding bits before ==', 'AB=='],
    ['non-zero padding bits before =', 'AAF='],
  ])('rejects %s', (_name, input) => {
    expect(() => decodeBase64(input)).toThrow('invalid base64');
  });
});

describe('verifySumsSignature (shared vectors with internal/ghrelease.VerifySums)', () => {
  it('has signature cases', () => {
    expect(vectors.signature.length).toBeGreaterThan(0);
  });

  // The files arrive as bytes; they are decoded the way check.ts decodes them.
  it.each(vectors.signature.map((c) => [c.name, c] as const))('%s', (_name, c) => {
    const sig = decodeReleaseText(new TextEncoder().encode(c.sig));
    const got = reasonOf(() => verifySumsSignature(new TextEncoder().encode(c.sums), sig, c.key));
    expect(got).toBe(c.want === 'ok' ? null : c.want);
  });

  it('is stricter than the cofactored check in noble, like Go', () => {
    // noble's verify (even with zip215: false) accepts a signature whose R has
    // a small-order component; Go's crypto/ed25519 and verifySumsSignature do not.
    const c = vectors.signature.find((v) => v.name.includes('small-order component in R'));
    expect(c).toBeDefined();
    const sig = decodeBase64(c!.sig.replace(/\n$/, ''));
    const msg = new TextEncoder().encode(c!.sums);
    expect(ed.verify(sig, msg, decodeBase64(c!.key), { zip215: false })).toBe(true);
    expect(reasonOf(() => verifySumsSignature(msg, c!.sig, c!.key))).toBe('bad_signature');
  });
});

describe('verifySumsSignature (in-test key)', () => {
  it('accepts the signature of the exact bytes', () => {
    expect(reasonOf(() => verifySumsSignature(SUMS, signatureFile(SUMS), PUBLIC_KEY))).toBeNull();
  });

  it('agrees with noble on signatures of many messages and their bit flips', () => {
    for (let i = 0; i < 40; i++) {
      const msg = new TextEncoder().encode(`${SUMS_TEXT}${i}`);
      const sig = ed.sign(msg, SEED);
      expect(reasonOf(() => verifySumsSignature(msg, signatureFile(msg), PUBLIC_KEY))).toBeNull();
      const flipped = sig.slice();
      flipped[i % 64] ^= 1 << i % 8;
      const flippedFile = `${Buffer.from(flipped).toString('base64')}\n`;
      expect(reasonOf(() => verifySumsSignature(msg, flippedFile, PUBLIC_KEY))).toBe('bad_signature');
    }
  });

  it('rejects a tampered SHA256SUMS', () => {
    const tampered = new TextEncoder().encode(SUMS_TEXT.replace('aaaa', 'aaab'));
    expect(reasonOf(() => verifySumsSignature(tampered, signatureFile(SUMS), PUBLIC_KEY))).toBe('bad_signature');
  });

  it('rejects everything while no release key is embedded', () => {
    expect(reasonOf(() => verifySumsSignature(SUMS, signatureFile(SUMS), ZERO_KEY))).toBe('no_key');
    expect(reasonOf(() => verifySumsSignature(SUMS, signatureFile(SUMS), 'short'))).toBe('no_key');
    expect(reasonOf(() => verifySumsSignature(SUMS, signatureFile(SUMS), ''))).toBe('no_key');
  });
});

describe('the embedded release key', () => {
  const pubkeyGo = readFileSync(join(REPO, 'internal', 'ghrelease', 'pubkey.go'), 'utf8');
  const goKey = /^const PublicKeyBase64 = "([^"]*)"$/m.exec(pubkeyGo)?.[1];

  it('is the key the hub and the agent embed (internal/ghrelease/pubkey.go)', () => {
    expect(goKey).toBeDefined();
    expect(meta.releasePublicKey).toBe(goKey);
  });

  it('fails closed while it is the all-zero placeholder', () => {
    if (meta.releasePublicKey !== ZERO_KEY) return; // a real release key is embedded
    expect(reasonOf(() => verifySumsSignature(SUMS, signatureFile(SUMS), meta.releasePublicKey))).toBe('no_key');
  });
});

describe('SHA256SUMS (shared vectors with internal/ghrelease.ParseSums)', () => {
  it('has parse cases', () => {
    expect(vectors.parse.length).toBeGreaterThan(0);
  });

  // Decoded from bytes the way check.ts decodes the downloaded file.
  it.each(vectors.parse.map((c) => [c.name, c] as const))('%s', (_name, c) => {
    expect(Object.fromEntries(parseSums(decodeReleaseText(new TextEncoder().encode(c.sums))))).toEqual(c.want);
  });

  it('keeps a byte order mark, like Go, instead of dropping it', () => {
    const text = decodeReleaseText(Uint8Array.of(0xef, 0xbb, 0xbf, 0x61));
    expect(text).toHaveLength(4);
    expect(text.endsWith('a')).toBe(true);
  });

  it('finds a listed file', () => {
    expect(expectedSha256(parseSums(SUMS_TEXT), 'OmniViewPlus_1.2.0_android.apk')).toBe('b'.repeat(64));
  });

  it('reports a file that is not listed', () => {
    expect(reasonOf(() => expectedSha256(parseSums(SUMS_TEXT), 'OmniViewPlus_9.9.9_android.apk'))).toBe('not_listed');
  });

  it('does not treat Object.prototype names as listed', () => {
    expect(reasonOf(() => expectedSha256(parseSums(SUMS_TEXT), 'constructor'))).toBe('not_listed');
  });

  it('compares the digest of the download with the listed one', () => {
    expect(reasonOf(() => assertSha256('b'.repeat(64), 'b'.repeat(64)))).toBeNull();
    expect(reasonOf(() => assertSha256('B'.repeat(64), 'b'.repeat(64)))).toBeNull();
    expect(reasonOf(() => assertSha256('c'.repeat(64), 'b'.repeat(64)))).toBe('checksum');
    expect(reasonOf(() => assertSha256('', ''))).toBe('checksum');
  });

  it('applies the SHA256SUMS name rule to asset names', () => {
    expect(isValidAssetName('OmniViewPlus_1.2.0_android.apk')).toBe(true);
    for (const bad of ['', '.hidden', '-rf', 'a/b', 'a..b', 'C:x', 'x'.repeat(256), 'filé']) {
      expect(isValidAssetName(bad)).toBe(false);
    }
  });
});
