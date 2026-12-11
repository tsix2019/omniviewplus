import { describe, expect, it } from 'vitest'
import {
  DASH, formatBytes, formatClock, formatDateTime, formatDuration, formatNumber, formatPercent, formatRate, formatRelative, formatValue,
} from './format'

describe('format', () => {
  it('formats bytes with binary units', () => {
    expect(formatBytes(0)).toBe('0 B')
    expect(formatBytes(1023)).toBe('1023 B')
    expect(formatBytes(1536)).toBe('1.5 KiB')
    expect(formatBytes(5 * 1024 ** 3)).toBe('5.0 GiB')
    expect(formatBytes(-2048)).toBe('-2.0 KiB')
    expect(formatBytes(null)).toBe(DASH)
    expect(formatBytes(Number.NaN)).toBe(DASH)
  })

  it('formats rates, percents, numbers and durations', () => {
    expect(formatRate(2048)).toBe('2.0 KiB/s')
    expect(formatPercent(12.345)).toBe('12.3%')
    expect(formatPercent(undefined)).toBe(DASH)
    expect(formatNumber(41.66, 1)).toBe('41.7')
    expect(formatDuration(45)).toBe('45s')
    expect(formatDuration(90)).toBe('1m 30s')
    expect(formatDuration(3600)).toBe('1h')
    expect(formatDuration(90000)).toBe('1d 1h')
    expect(formatDuration(0)).toBe('0s')
  })

  it('formats by unit', () => {
    expect(formatValue('percent', 50)).toBe('50.0%')
    expect(formatValue('bytes', 1024)).toBe('1.0 KiB')
    expect(formatValue('bps', 1024)).toBe('1.0 KiB/s')
    expect(formatValue('number', 1.234)).toBe('1.23')
    expect(formatValue('seconds', 60)).toBe('1m')
    expect(formatValue('ms', 12.4)).toBe('12 ms')
  })

  it('formats times', () => {
    expect(formatDateTime(0)).toBe(DASH)
    expect(formatDateTime(1_790_000_000_000, 'en')).toMatch(/2026/)
    expect(formatClock(1_790_000_000_000, 'en')).toMatch(/\d{1,2}:\d{2}/)
    const now = 1_790_000_000_000
    expect(formatRelative(now - 30_000, now, 'en')).toBe('30 seconds ago')
    expect(formatRelative(now - 2 * 3_600_000, now, 'en')).toBe('2 hours ago')
    expect(formatRelative(now - 3 * 86_400_000, now, 'en')).toBe('3 days ago')
    expect(formatRelative(0, now, 'en')).toBe(DASH)
  })
})
