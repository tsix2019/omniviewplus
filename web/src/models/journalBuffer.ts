import { COMMON_UNITS, isUnitName, type JournalEntry } from './journalStream'

// JournalBuffer keeps the newest max entries, and at most maxChars characters
// of text in total (an entry has up to 8 KiB of text); the newest entry is
// always kept. dropped counts the entries given up since the last clear().
export class JournalBuffer {
  private items: JournalEntry[] = []
  private chars = 0
  dropped = 0

  constructor(
    private readonly max: number,
    private readonly maxChars = Number.POSITIVE_INFINITY,
  ) {}

  add(e: JournalEntry): void {
    this.items.push(e)
    this.chars += e.text.length
    let over = Math.max(0, this.items.length - this.max)
    let chars = this.chars
    for (let i = 0; i < over; i++) chars -= this.items[i]!.text.length
    while (chars > this.maxChars && over < this.items.length - 1) {
      chars -= this.items[over]!.text.length
      over++
    }
    if (over > 0) {
      this.items.splice(0, over)
      this.chars = chars
      this.dropped += over
    }
  }

  clear(): void {
    this.items = []
    this.chars = 0
    this.dropped = 0
  }

  get entries(): readonly JournalEntry[] {
    return this.items
  }
}

export function filterEntries(entries: readonly JournalEntry[], keyword: string): JournalEntry[] {
  const needle = keyword.trim().toLowerCase()
  if (needle === '') return [...entries]
  return entries.filter((e) => e.text.toLowerCase().includes(needle) || e.unit.toLowerCase().includes(needle))
}

// formatEntries renders entries for download: one line per entry,
// "ISO time<TAB>level<TAB>unit<TAB>text", with backslashes and newlines of
// the text escaped so that every entry stays on its own line.
export function formatEntries(entries: readonly JournalEntry[]): string {
  return entries
    .map((e) => `${new Date(e.ts).toISOString()}\t${e.priority}\t${e.unit}\t${e.text.replace(/\\/g, '\\\\').replace(/\n/g, '\\n')}\n`)
    .join('')
}

// unitOptions lists the failed units of the device first, then the common
// units, without duplicates. A failed unit that is not a valid unit name
// (the hub would refuse it) is left out.
export function unitOptions(failedUnits: readonly string[]): string[] {
  return [...new Set([...failedUnits.filter(isUnitName), ...COMMON_UNITS])]
}
