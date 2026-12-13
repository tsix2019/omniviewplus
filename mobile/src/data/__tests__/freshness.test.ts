import { freshness, STALE_AFTER_MS } from '../freshness';

const NOW = 10_000_000;

describe('freshness', () => {
  const base = { updatedAt: NOW - 5_000, isFetching: false, isError: false, online: true, now: NOW };

  it('is fresh without data or with recent data', () => {
    expect(freshness({ ...base, updatedAt: 0, online: false })).toEqual({ kind: 'fresh' });
    expect(freshness(base)).toEqual({ kind: 'fresh' });
    expect(freshness({ ...base, isFetching: true })).toEqual({ kind: 'fresh' });
  });

  it('reports offline before anything else', () => {
    expect(freshness({ ...base, online: false, isError: true })).toEqual({ kind: 'offline', updatedAt: base.updatedAt });
  });

  it('reports a failed refresh while showing older data', () => {
    expect(freshness({ ...base, isError: true })).toEqual({ kind: 'failed', updatedAt: base.updatedAt });
  });

  it('reports refreshing only when the shown data is old', () => {
    const old = NOW - STALE_AFTER_MS - 1;
    expect(freshness({ ...base, updatedAt: old, isFetching: true })).toEqual({ kind: 'refreshing', updatedAt: old });
    expect(freshness({ ...base, updatedAt: NOW - STALE_AFTER_MS, isFetching: true })).toEqual({ kind: 'fresh' });
    expect(freshness({ ...base, updatedAt: old })).toEqual({ kind: 'fresh' });
  });

  it('treats a time that is not a real timestamp as no data', () => {
    for (const updatedAt of [Number.NaN, Number.POSITIVE_INFINITY, -1]) {
      expect(freshness({ ...base, updatedAt, online: false })).toEqual({ kind: 'fresh' });
    }
  });

  it('does not call data from the future (a clock set back) old', () => {
    expect(freshness({ ...base, updatedAt: NOW + 3_600_000, isFetching: true })).toEqual({ kind: 'fresh' });
  });
});
