// Log text is raw container output (the hub only makes it valid UTF-8), so
// whatever a container prints reaches this code. It is shown as plain text,
// never as HTML; this file removes what could still mislead the reader:
// terminal escape sequences, control characters and bidi controls.

// Escape sequences, tried in this order at each ESC:
// - CSI: ESC [ parameter bytes, intermediate bytes, final byte (colours, cursor moves);
// - OSC, DCS, SOS, PM, APC: ESC ] P X ^ _ up to BEL or ST (ESC \), or the end of the line
//   (window titles, hyperlinks);
// - any other ESC sequence: ESC, intermediate bytes, final byte (charset selection, ESC 7).
const ANSI = /\u001b\[[0-?]*[ -/]*[@-~]|\u001b[\]PX^_][^\u0007\u001b]*(?:\u0007|\u001b\\|$)|\u001b[ -/]*[0-~]/g
// C0 controls other than tab, DEL and C1 controls; a lone ESC left over ends up here too.
const CONTROLS = /[\u0000-\u0008\u000a-\u001f\u007f-\u009f]/g
// Bidi embeddings, overrides and isolates (LRE … RLO, LRI … PDI): they reorder the text a reader sees.
const BIDI = /[\u202a-\u202e\u2066-\u2069]/g

// MAX_LINE_CHARS bounds one line: a container that never prints a newline
// would otherwise grow the unfinished line without limit. Longer lines are
// cut into pieces of this length.
export const MAX_LINE_CHARS = 8192

export function stripAnsi(s: string): string {
  return s.replace(ANSI, '')
}

// clean makes one line of untrusted text safe to read: no escape sequences,
// control or bidi characters, and no final carriage return.
export function clean(line: string): string {
  return stripAnsi(line.endsWith('\r') ? line.slice(0, -1) : line)
    .replace(CONTROLS, '')
    .replace(BIDI, '')
}

// cut splits s into pieces of at most MAX_LINE_CHARS, never between the two
// halves of a surrogate pair.
function cut(s: string): string[] {
  const pieces: string[] = []
  let rest = s
  while (rest.length > MAX_LINE_CHARS) {
    let at = MAX_LINE_CHARS
    const code = rest.charCodeAt(at - 1)
    if (code >= 0xd800 && code <= 0xdbff) at--
    pieces.push(rest.slice(0, at))
    rest = rest.slice(at)
  }
  pieces.push(rest)
  return pieces
}

// LineAssembler turns raw log chunks into complete lines. A chunk may hold
// several lines and may end in the middle of one; the unfinished rest is kept
// (unstripped, so a split escape sequence is still removed) until more text
// or flush() arrives.
export class LineAssembler {
  private partial = ''

  push(text: string): string[] {
    const parts = (this.partial + text).split('\n')
    const rest = cut(parts.pop() ?? '')
    this.partial = rest.pop() ?? ''
    return [...parts.flatMap(cut), ...rest].map(clean)
  }

  flush(): string[] {
    if (this.partial === '') return []
    const line = clean(this.partial)
    this.partial = ''
    return [line]
  }
}

// LineBuffer keeps the newest max lines, and at most maxChars characters.
export class LineBuffer {
  private items: string[] = []
  private chars = 0
  dropped = 0

  constructor(
    private readonly max: number,
    private readonly maxChars: number = Number.POSITIVE_INFINITY,
  ) {}

  add(lines: string[]): void {
    for (const line of lines) {
      this.items.push(line)
      this.chars += line.length
    }
    let over = Math.max(0, this.items.length - this.max)
    for (let i = 0; i < over; i++) this.chars -= this.items[i]!.length
    while (this.chars > this.maxChars && over < this.items.length) this.chars -= this.items[over++]!.length
    if (over > 0) {
      this.items.splice(0, over)
      this.dropped += over
    }
  }

  clear(): void {
    this.items = []
    this.chars = 0
    this.dropped = 0
  }

  get lines(): readonly string[] {
    return this.items
  }
}

export function filterLines(lines: readonly string[], keyword: string): string[] {
  const needle = keyword.trim().toLowerCase()
  if (needle === '') return [...lines]
  return lines.filter((line) => line.toLowerCase().includes(needle))
}
