import { describe, expect, it } from 'vitest'
import { clean, filterLines, LineAssembler, LineBuffer, MAX_LINE_CHARS, stripAnsi } from './lineAssembler'

describe('LineAssembler', () => {
  it('joins a line that is split across chunks', () => {
    const a = new LineAssembler()
    expect(a.push('GET / 2')).toEqual([])
    expect(a.push('00\nGET /a 404\nPOST')).toEqual(['GET / 200', 'GET /a 404'])
    expect(a.push(' /b 201\n')).toEqual(['POST /b 201'])
    expect(a.flush()).toEqual([])
  })
  it('flushes the unfinished last line once', () => {
    const a = new LineAssembler()
    a.push('no newline at the end')
    expect(a.flush()).toEqual(['no newline at the end'])
    expect(a.flush()).toEqual([])
  })
  it('keeps empty lines, drops carriage returns and ANSI colours', () => {
    const a = new LineAssembler()
    expect(a.push('a\r\n\n\u001b[31mred\u001b[0m\n')).toEqual(['a', '', 'red'])
  })
  it('strips an escape sequence that is split across chunks', () => {
    const a = new LineAssembler()
    a.push('x\u001b[3')
    expect(a.push('1my\n')).toEqual(['xy'])
  })
  it('removes control characters other than tab, and bidi controls', () => {
    const a = new LineAssembler()
    // A bell, a backspace, a lone carriage return in the middle, DEL and a C1 control.
    expect(a.push('a\u0007b\u0008c\rd\u007fe\u0085f\tg\n')).toEqual(['abcdef\tg'])
    // Right-to-left override and isolates would reorder what the reader sees.
    expect(a.push('user=\u202eevil\u202c ok \u2066x\u2069 \u202ay\u202d\n')).toEqual(['user=evil ok x y'])
  })
  it('splits a line that never ends, so the unfinished rest stays bounded', () => {
    const a = new LineAssembler()
    const long = 'x'.repeat(MAX_LINE_CHARS * 2 + 5)
    expect(a.push(long)).toEqual(['x'.repeat(MAX_LINE_CHARS), 'x'.repeat(MAX_LINE_CHARS)])
    expect(a.flush()).toEqual(['xxxxx'])
  })
})

describe('stripAnsi', () => {
  it('removes cursor and colour sequences', () => {
    expect(stripAnsi('\u001b[1;32mok\u001b[0m \u001b[2Kdone')).toBe('ok done')
  })
  it('removes OSC sequences such as titles and hyperlinks, and other escapes', () => {
    expect(stripAnsi('\u001b]0;fake title\u0007a')).toBe('a')
    expect(stripAnsi('\u001b]8;;https://evil.example\u001b\\click\u001b]8;;\u001b\\')).toBe('click')
    expect(stripAnsi('\u001b(Bb\u001b7c\u001b8')).toBe('bc')
    expect(stripAnsi('\u001b]0;never terminated')).toBe('')
  })
})

describe('clean', () => {
  it('removes escapes, controls, bidi controls and a final carriage return from one line', () => {
    expect(clean('\u001b]0;t\u0007No such\u0007 \u202econtainer\r')).toBe('No such container')
  })
})

describe('LineBuffer', () => {
  it('drops the oldest lines beyond the limit and counts them', () => {
    const b = new LineBuffer(3)
    b.add(['1', '2'])
    b.add(['3', '4', '5'])
    expect(b.lines).toEqual(['3', '4', '5'])
    expect(b.dropped).toBe(2)
    b.clear()
    expect(b.lines).toEqual([])
    expect(b.dropped).toBe(0)
  })
  it('also drops the oldest lines beyond a character budget', () => {
    const b = new LineBuffer(100, 10)
    b.add(['aaaa', 'bbbb'])
    b.add(['cccc'])
    expect(b.lines).toEqual(['bbbb', 'cccc'])
    expect(b.dropped).toBe(1)
  })
})

describe('filterLines', () => {
  it('matches case-insensitively and returns everything for an empty keyword', () => {
    const lines = ['Error: boom', 'ok', 'another ERROR']
    expect(filterLines(lines, 'error')).toEqual(['Error: boom', 'another ERROR'])
    expect(filterLines(lines, '')).toEqual(lines)
  })
})
