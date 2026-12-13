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

  it('formats sizes in binary units', () => {
    expect(formatBytes(512)).toBe('512 B');
    expect(formatBytes(1536)).toBe('1.5 KiB');
    expect(formatBytes(17179869184)).toBe('16 GiB');
    expect(formatBytes(512110190592)).toBe('477 GiB');
    expect(formatBytes(null)).toBe(DASH);
  });

  it('formats rates in decimal units', () => {
    expect(formatRate(500)).toBe('500 B/s');
    expect(formatRate(1000)).toBe('1 kB/s');
    expect(formatRate(1_500_000)).toBe('1.5 MB/s');
    expect(formatRate(25_000_000)).toBe('25 MB/s');
    expect(formatRate(undefined)).toBe(DASH);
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
