import { createUtf8Decoder } from '../utf8';

const encoder = new TextEncoder();

function decodeInPieces(bytes: Uint8Array, cuts: number[]): string {
  const decoder = createUtf8Decoder();
  let out = '';
  let start = 0;
  for (const cut of [...cuts, bytes.length]) {
    out += decoder.decode(bytes.subarray(start, cut));
    start = cut;
  }
  return out + decoder.end();
}

describe('createUtf8Decoder', () => {
  it('decodes ASCII, 2-, 3- and 4-byte characters', () => {
    const text = 'ok é 中文 \u{1F4F1}';
    expect(decodeInPieces(encoder.encode(text), [])).toBe(text);
  });

  it('joins a Chinese character split across two chunks', () => {
    const bytes = encoder.encode('中'); // E4 B8 AD
    expect(bytes).toHaveLength(3);
    const decoder = createUtf8Decoder();
    expect(decoder.decode(bytes.subarray(0, 2))).toBe('');
    expect(decoder.decode(bytes.subarray(2))).toBe('中');
    expect(decoder.end()).toBe('');
  });

  it('joins a 4-byte character split at every position, one byte at a time too', () => {
    const bytes = encoder.encode('a\u{1F4F1}b');
    for (let cut = 1; cut < bytes.length; cut += 1) {
      expect(decodeInPieces(bytes, [cut])).toBe('a\u{1F4F1}b');
    }
    expect(decodeInPieces(bytes, Array.from({ length: bytes.length - 1 }, (_, i) => i + 1))).toBe('a\u{1F4F1}b');
  });

  it('decodes every split of a mixed string the same as the whole', () => {
    const text = 'event: device.status\ndata: {"name":"客厅路由器 \u{1F600}","x":"ü"}\n\n';
    const bytes = encoder.encode(text);
    for (let a = 1; a < bytes.length; a += 1) {
      for (let b = a; b < bytes.length; b += 7) {
        expect(decodeInPieces(bytes, a === b ? [a] : [a, b])).toBe(text);
      }
    }
  });

  it('replaces invalid sequences like TextDecoder does', () => {
    const reference = new TextDecoder('utf-8', { ignoreBOM: true });
    const samples = [
      [0xff],
      [0xc0, 0x80],
      [0xed, 0xa0, 0x80], // a UTF-16 surrogate
      [0xf4, 0x90, 0x80, 0x80], // above U+10FFFF
      [0xe4, 0xb8, 0x41], // truncated, then ASCII
      [0x80, 0x41],
      [0xf0, 0x9f, 0x92],
      [0xef, 0xbb, 0xbf, 0x41], // a byte order mark is kept as U+FEFF
    ];
    for (const sample of samples) {
      const bytes = Uint8Array.from(sample);
      expect(decodeInPieces(bytes, [])).toBe(reference.decode(bytes));
    }
  });

  it('flushes a truncated character at the end as U+FFFD', () => {
    const decoder = createUtf8Decoder();
    expect(decoder.decode(Uint8Array.from([0x41, 0xe4, 0xb8]))).toBe('A');
    expect(decoder.end()).toBe('�');
    expect(decoder.decode(Uint8Array.from([0x42]))).toBe('B');
  });

  it('matches TextDecoder on random bytes split at random places', () => {
    let seed = 12345;
    const next = () => {
      seed = (seed * 1103515245 + 12345) % 2 ** 31;
      return seed / 2 ** 31;
    };
    const reference = new TextDecoder('utf-8', { ignoreBOM: true });
    const pool = encoder.encode('aé中\u{1F4F1}');
    for (let round = 0; round < 300; round += 1) {
      const length = Math.floor(next() * 40);
      const bytes = new Uint8Array(length);
      for (let i = 0; i < length; i += 1) {
        // Mostly valid bytes, sometimes anything.
        bytes[i] = next() < 0.8 ? pool[Math.floor(next() * pool.length)] : Math.floor(next() * 256);
      }
      const cuts = [...new Set(Array.from({ length: 4 }, () => Math.floor(next() * (length + 1))))].sort((x, y) => x - y);
      expect(decodeInPieces(bytes, cuts)).toBe(reference.decode(bytes));
    }
  });

  it('handles long chunks', () => {
    const text = '中'.repeat(50000);
    expect(decodeInPieces(encoder.encode(text), [1])).toBe(text);
  });
});
