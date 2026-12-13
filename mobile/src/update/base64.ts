const ALPHABET = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/';
const VALUES = new Map([...ALPHABET].map((c, i) => [c, i] as const));
const STRICT = /^(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=)?$/;

/**
 * Decodes standard (RFC 4648 section 4) padded base64 strictly, like Go's
 * base64.StdEncoding.Strict() on input without line breaks: no whitespace, no
 * url-safe characters, padding only at the end, and the unused bits before
 * the padding must be zero (so every byte string has exactly one encoding).
 */
export function decodeBase64(text: string): Uint8Array {
  if (!STRICT.test(text)) throw new Error('invalid base64');
  const padding = text.endsWith('==') ? 2 : text.endsWith('=') ? 1 : 0;
  if (padding > 0) {
    const last = VALUES.get(text[text.length - padding - 1]) ?? 0;
    if ((last & (padding === 2 ? 0x0f : 0x03)) !== 0) throw new Error('invalid base64');
  }
  const out = new Uint8Array((text.length / 4) * 3 - padding);
  let o = 0;
  for (let i = 0; i < text.length; i += 4) {
    let n = 0;
    for (let j = 0; j < 4; j++) n = (n << 6) | (VALUES.get(text[i + j]) ?? 0);
    for (const shift of [16, 8, 0]) {
      if (o < out.length) out[o++] = (n >> shift) & 0xff;
    }
  }
  return out;
}

export function toHex(bytes: Uint8Array): string {
  let hex = '';
  for (const b of bytes) hex += b.toString(16).padStart(2, '0');
  return hex;
}
