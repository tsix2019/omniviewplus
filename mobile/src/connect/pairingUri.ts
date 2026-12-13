import { normalizeHubUrl } from './url';

export interface PairingTarget {
  baseUrl: string;
  code: string;
  /** The 128-bit key of a scanned QR code (P4-e). A secret: never log, store or show it. */
  key: string;
  insecure: boolean;
}

/** The hub's one-time code: 8 digits (MobilePairStart.code). Spaces and dashes are ignored. */
export function normalizePairCode(input: string): string | null {
  const code = input.replace(/[\s-]/g, '');
  return /^[0-9]{8}$/.test(code) ? code : null;
}

const PAIR_KEY = /^[A-Za-z0-9_-]{22}$/;

function first(value: string | string[] | undefined): string | undefined {
  return Array.isArray(value) ? value[0] : value;
}

/** Reads `u` (hub address), `c` (code) and `k` (key), as in ovp://pair?u=…&c=…&k=… (P4-e). */
export function pairingFromParams(params: {
  u?: string | string[];
  c?: string | string[];
  k?: string | string[];
}): PairingTarget | null {
  const rawUrl = first(params.u);
  const rawCode = first(params.c);
  const key = first(params.k);
  if (!rawUrl || !rawCode || !key || !PAIR_KEY.test(key)) return null;
  const url = normalizeHubUrl(rawUrl);
  const code = normalizePairCode(rawCode);
  if (!url.ok || code === null) return null;
  return { baseUrl: url.url, code, key, insecure: url.insecure };
}

const KNOWN_PARAMS: ReadonlySet<string> = new Set(['u', 'c', 'k']);

/**
 * Parses the text of a scanned QR code. Anything but exactly
 * ovp://pair?u=&c=&k= is refused: other schemes or hosts, unknown or repeated
 * parameters, fragments. The format is frozen: a parameter the hub adds
 * later makes older apps refuse the code.
 */
export function parsePairingUri(data: string): PairingTarget | null {
  const match = /^ovp:\/\/pair\/?\?([^#]*)$/i.exec(data.trim());
  if (!match) return null;
  const params: Record<string, string> = {};
  for (const part of match[1].split('&')) {
    const eq = part.indexOf('=');
    if (eq <= 0) return null;
    const name = part.slice(0, eq);
    if (!KNOWN_PARAMS.has(name) || name in params) return null;
    try {
      params[name] = decodeURIComponent(part.slice(eq + 1).replace(/\+/g, ' '));
    } catch {
      return null;
    }
  }
  return pairingFromParams(params);
}
