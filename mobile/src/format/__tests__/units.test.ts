import { DASH, formatBytes, formatLatency, formatNumber, formatPercent, formatRate, usageTone } from '../units';

describe('units', () => {
  it('formats percentages without trailing zeros', () => {
    expect(formatPercent(12.5)).toBe('12.5%');
    expect(formatPercent(48)).toBe('48%');
    expect(formatPercent(12.345)).toBe('12.3%');
    expect(formatPercent(99.16666, 2)).toBe('99.17%');
    expect(formatPercent(null)).toBe(DASH);
    expect(formatPercent(Number.NaN)).toBe(DASH);
  });

  it('formats plain numbers', () => {
    expect(formatNumber(0.523, 2)).toBe('0.52');
    expect(formatNumber(97, 2)).toBe('97');
    expect(formatNumber(55.4)).toBe('55');
    expect(formatNumber(undefined)).toBe(DASH);
  });

  // Expected values are what web/src/utils/format.ts prints for the same input.
  it('formats sizes like the web panel (1024-based, one decimal above bytes)', () => {
    expect(formatBytes(512)).toBe('512 B');
    expect(formatBytes(1536)).toBe('1.5 KiB');
    expect(formatBytes(17179869184)).toBe('16.0 GiB');
    expect(formatBytes(512110190592)).toBe('476.9 GiB');
    expect(formatBytes(-2048)).toBe('-2.0 KiB');
    expect(formatBytes(null)).toBe(DASH);
  });

  it('switches unit exactly at 1024', () => {
    expect(formatBytes(0)).toBe('0 B');
    expect(formatBytes(1023)).toBe('1023 B');
    expect(formatBytes(1024)).toBe('1.0 KiB');
    expect(formatBytes(1024 ** 2)).toBe('1.0 MiB');
    expect(formatBytes(1024 ** 5)).toBe('1.0 PiB');
    expect(formatBytes(1024 ** 6)).toBe('1024.0 PiB');
  });

  it('formats rates like the web panel (1024-based, /s)', () => {
    expect(formatRate(500)).toBe('500 B/s');
    expect(formatRate(1000)).toBe('1000 B/s');
    expect(formatRate(1_500_000)).toBe('1.4 MiB/s');
    expect(formatRate(25_000_000)).toBe('23.8 MiB/s');
    expect(formatRate(undefined)).toBe(DASH);
  });

  it('falls back to a dash for NaN and infinities in every formatter', () => {
    for (const bad of [Number.NaN, Infinity, -Infinity]) {
      expect(formatBytes(bad)).toBe(DASH);
      expect(formatRate(bad)).toBe(DASH);
      expect(formatPercent(bad)).toBe(DASH);
      expect(formatNumber(bad)).toBe(DASH);
      expect(formatLatency(bad)).toBe(DASH);
      expect(usageTone(bad)).toBe('default');
    }
  });

  it('keeps huge values readable', () => {
    expect(formatBytes(1e30)).toMatch(/ PiB$/);
    expect(formatLatency(-5)).toBe('-5 ms');
  });

  it('formats latency', () => {
    expect(formatLatency(12.4)).toBe('12 ms');
    expect(formatLatency(1500)).toBe('1.5 s');
  });

  it('colors usage by threshold', () => {
    expect(usageTone(null)).toBe('default');
    expect(usageTone(74.9)).toBe('default');
    expect(usageTone(75)).toBe('warning');
    expect(usageTone(90)).toBe('danger');
  });
});
