// Semantic Versioning 2.0.0 comparison with the same rules as the Go package
// internal/semver: one leading "v" is tolerated, build metadata is ignored, a
// pre-release sorts below its release, and an invalid version sorts below any
// valid one (two invalid versions are equal). Both implementations are tested
// against internal/semver/testdata/vectors.json.

interface Parsed {
  major: string;
  minor: string;
  patch: string;
  /** Dot-separated pre-release identifiers; null for a release. */
  pre: string[] | null;
}

const IDENTIFIER = /^[0-9A-Za-z-]+$/;

function isNumeric(s: string): boolean {
  return /^[0-9]+$/.test(s);
}

function hasLeadingZero(s: string): boolean {
  return s.length > 1 && s[0] === '0';
}

function validIdentifiers(s: string, pre: boolean): boolean {
  for (const id of s.split('.')) {
    if (id === '' || !IDENTIFIER.test(id)) return false;
    if (pre && isNumeric(id) && hasLeadingZero(id)) return false;
  }
  return true;
}

function parse(input: string): Parsed | null {
  let s = input.startsWith('v') ? input.slice(1) : input;
  const plus = s.indexOf('+');
  if (plus >= 0) {
    if (!validIdentifiers(s.slice(plus + 1), false)) return null;
    s = s.slice(0, plus);
  }
  let pre: string[] | null = null;
  const dash = s.indexOf('-');
  if (dash >= 0) {
    if (!validIdentifiers(s.slice(dash + 1), true)) return null;
    pre = s.slice(dash + 1).split('.');
    s = s.slice(0, dash);
  }
  const core = s.split('.');
  if (core.length !== 3) return null;
  for (const n of core) {
    if (!isNumeric(n) || hasLeadingZero(n)) return null;
  }
  return { major: core[0], minor: core[1], patch: core[2], pre };
}

/** Compares decimal strings without leading zeros; works for any length. */
function compareNumeric(a: string, b: string): -1 | 0 | 1 {
  if (a.length !== b.length) return a.length < b.length ? -1 : 1;
  if (a === b) return 0;
  return a < b ? -1 : 1;
}

function compareIdentifier(a: string, b: string): -1 | 0 | 1 {
  const na = isNumeric(a);
  const nb = isNumeric(b);
  if (na && nb) return compareNumeric(a, b);
  if (na) return -1; // numeric identifiers sort below alphanumeric ones
  if (nb) return 1;
  if (a === b) return 0;
  return a < b ? -1 : 1;
}

function comparePre(a: string[] | null, b: string[] | null): -1 | 0 | 1 {
  if (a === null && b === null) return 0;
  if (a === null) return 1; // a release is higher than any of its pre-releases
  if (b === null) return -1;
  for (let i = 0; i < a.length && i < b.length; i++) {
    const c = compareIdentifier(a[i], b[i]);
    if (c !== 0) return c;
  }
  if (a.length === b.length) return 0;
  return a.length < b.length ? -1 : 1;
}

export function valid(s: string): boolean {
  return parse(s) !== null;
}

export function compare(a: string, b: string): -1 | 0 | 1 {
  const va = parse(a);
  const vb = parse(b);
  if (va === null && vb === null) return 0;
  if (va === null) return -1;
  if (vb === null) return 1;
  return (
    compareNumeric(va.major, vb.major) ||
    compareNumeric(va.minor, vb.minor) ||
    compareNumeric(va.patch, vb.patch) ||
    comparePre(va.pre, vb.pre)
  );
}

export function isPrerelease(s: string): boolean {
  return parse(s)?.pre != null;
}
