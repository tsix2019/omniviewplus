export interface Utf8Decoder {
  /** Decodes the next chunk. A character split across chunks comes out whole with the chunk that completes it. */
  decode(bytes: Uint8Array): string;
  /** Ends the stream: an unfinished character becomes U+FFFD. The decoder can then be reused. */
  end(): string;
}

const REPLACEMENT = 0xfffd;
// Small enough for any engine's argument limit in String.fromCharCode(...units).
const BATCH = 1024;

/**
 * Incremental UTF-8 decoder following the WHATWG Encoding Standard (the same
 * output as TextDecoder with `fatal: false` and `ignoreBOM: true`; the SSE
 * parser drops a leading byte order mark itself). The SSE stream uses it instead of
 * TextDecoder's `{ stream: true }` mode, which Hermes is not verified to
 * support (phase 4 plan 2 preflight C3, D10).
 */
export function createUtf8Decoder(): Utf8Decoder {
  let codePoint = 0;
  let bytesSeen = 0;
  let bytesNeeded = 0;
  let lower = 0x80;
  let upper = 0xbf;

  function reset(): void {
    codePoint = 0;
    bytesSeen = 0;
    bytesNeeded = 0;
    lower = 0x80;
    upper = 0xbf;
  }

  return {
    decode(bytes) {
      const units: number[] = [];
      let out = '';
      const emit = (cp: number) => {
        if (cp > 0xffff) {
          const v = cp - 0x10000;
          units.push(0xd800 + (v >> 10), 0xdc00 + (v & 0x3ff));
        } else {
          units.push(cp);
        }
        if (units.length >= BATCH) {
          out += String.fromCharCode(...units);
          units.length = 0;
        }
      };

      let i = 0;
      while (i < bytes.length) {
        const byte = bytes[i];
        if (bytesNeeded === 0) {
          i += 1;
          if (byte <= 0x7f) {
            emit(byte);
          } else if (byte >= 0xc2 && byte <= 0xdf) {
            bytesNeeded = 1;
            codePoint = byte & 0x1f;
          } else if (byte >= 0xe0 && byte <= 0xef) {
            if (byte === 0xe0) lower = 0xa0;
            if (byte === 0xed) upper = 0x9f;
            bytesNeeded = 2;
            codePoint = byte & 0x0f;
          } else if (byte >= 0xf0 && byte <= 0xf4) {
            if (byte === 0xf0) lower = 0x90;
            if (byte === 0xf4) upper = 0x8f;
            bytesNeeded = 3;
            codePoint = byte & 0x07;
          } else {
            emit(REPLACEMENT);
          }
          continue;
        }
        if (byte < lower || byte > upper) {
          // The sequence is broken: replace it and read this byte afresh.
          reset();
          emit(REPLACEMENT);
          continue;
        }
        i += 1;
        lower = 0x80;
        upper = 0xbf;
        codePoint = (codePoint << 6) | (byte & 0x3f);
        bytesSeen += 1;
        if (bytesSeen === bytesNeeded) {
          const cp = codePoint;
          reset();
          emit(cp);
        }
      }
      if (units.length > 0) out += String.fromCharCode(...units);
      return out;
    },
    end() {
      if (bytesNeeded === 0) return '';
      reset();
      return String.fromCharCode(REPLACEMENT);
    },
  };
}
