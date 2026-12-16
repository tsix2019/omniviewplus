import { describe, expect, it } from 'vitest'
import { filterEntries, formatEntries, JournalBuffer, unitOptions } from './journalBuffer'
import type { JournalEntry } from './journalStream'

const e = (text: string, unit = 'a.service', ts = 0): JournalEntry => ({ ts, unit, priority: 'info', text })

describe('JournalBuffer', () => {
  it('keeps the newest entries and counts the dropped ones', () => {
    const b = new JournalBuffer(2)
    b.add(e('1'))
    b.add(e('2'))
    b.add(e('3'))
    expect(b.entries.map((x) => x.text)).toEqual(['2', '3'])
    expect(b.dropped).toBe(1)
    b.clear()
    expect(b.entries).toEqual([])
    expect(b.dropped).toBe(0)
  })

  it('also bounds the total text length, keeping at least the newest entry', () => {
    const b = new JournalBuffer(100, 10)
    b.add(e('aaaa'))
    b.add(e('bbbb'))
    b.add(e('cccc'))
    expect(b.entries.map((x) => x.text)).toEqual(['bbbb', 'cccc'])
    expect(b.dropped).toBe(1)
    b.add(e('x'.repeat(50)))
    expect(b.entries.map((x) => x.text.length)).toEqual([50])
    expect(b.dropped).toBe(3)
  })
})

describe('filterEntries', () => {
  it('matches text and unit case-insensitively', () => {
    const list = [e('Disk FULL', 'a.service'), e('ok', 'nginx.service'), e('fine')]
    expect(filterEntries(list, 'full').map((x) => x.text)).toEqual(['Disk FULL'])
    expect(filterEntries(list, 'NGINX').map((x) => x.text)).toEqual(['ok'])
    expect(filterEntries(list, '  ')).toHaveLength(3)
  })
})

describe('formatEntries', () => {
  it('writes one tab-separated line per entry with an ISO time', () => {
    expect(formatEntries([e('boom', 'x.service', 1790000000123), { ts: 0, unit: '', priority: 'err', text: 'a\nb\\n' }])).toBe(
      '2026-09-21T14:13:20.123Z\tinfo\tx.service\tboom\n1970-01-01T00:00:00.000Z\terr\t\ta\\nb\\\\n\n',
    )
  })
})

describe('unitOptions', () => {
  it('lists failed units first, then the common ones, without duplicates', () => {
    const opts = unitOptions(['backup.service', 'ssh.service'])
    expect(opts.slice(0, 2)).toEqual(['backup.service', 'ssh.service'])
    expect(opts.filter((u) => u === 'ssh.service')).toHaveLength(1)
    expect(opts).toContain('docker.service')
  })

  it('leaves out failed units that are not valid unit names', () => {
    expect(unitOptions(['-f', 'ok.service'])[0]).toBe('ok.service')
    expect(unitOptions(['-f'])).not.toContain('-f')
  })
})
