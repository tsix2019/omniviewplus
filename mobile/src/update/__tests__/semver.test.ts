import { readFileSync } from 'node:fs';
import { join } from 'node:path';

import { compare, isPrerelease, valid } from '../semver';

interface Vectors {
  valid: { in: string; want: boolean }[];
  compare: { a: string; b: string; want: number }[];
  ordered: string[];
}

// mobile/src/update/__tests__ -> repository root
const vectors: Vectors = JSON.parse(
  readFileSync(join(__dirname, '..', '..', '..', '..', 'internal', 'semver', 'testdata', 'vectors.json'), 'utf8'),
);

describe('semver (shared vectors with internal/semver)', () => {
  it.each(vectors.valid.map((c) => [c.in, c.want] as const))('valid(%j) is %s', (input, want) => {
    expect(valid(input)).toBe(want);
  });

  it.each(vectors.compare.map((c) => [c.a, c.b, c.want] as const))('compare(%j, %j) is %d', (a, b, want) => {
    expect(compare(a, b)).toBe(want);
  });

  it('orders the SemVer 2.0.0 section 11 example', () => {
    const { ordered } = vectors;
    for (let i = 0; i < ordered.length; i++) {
      for (let j = 0; j < ordered.length; j++) {
        expect([ordered[i], ordered[j], compare(ordered[i], ordered[j])]).toEqual([
          ordered[i],
          ordered[j],
          Math.sign(i - j),
        ]);
      }
    }
  });
});

describe('isPrerelease', () => {
  it('is true only for valid versions with a pre-release part', () => {
    expect(isPrerelease('1.0.0-rc.1')).toBe(true);
    expect(isPrerelease('v1.0.0-rc.1+b')).toBe(true);
    expect(isPrerelease('1.0.0+build')).toBe(false);
    expect(isPrerelease('1.0.0')).toBe(false);
    expect(isPrerelease('dev')).toBe(false);
  });
});
