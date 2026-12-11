// Writes the PWA icons as PNG files without dependencies (node:zlib only).
// The artwork matches public/favicon.svg: a blue-violet rounded square with a
// white ring and dot. Run `pnpm --dir web run icons` and commit the output.
import { mkdirSync, writeFileSync } from 'node:fs'
import { deflateSync } from 'node:zlib'

const OUT = new URL('../public/icons/', import.meta.url)
const SAMPLES = 4 // supersampling per axis for anti-aliasing

const CRC_TABLE = Array.from({ length: 256 }, (_, n) => {
  let c = n
  for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1
  return c >>> 0
})

function crc32(buf) {
  let c = 0xffffffff
  for (const b of buf) c = CRC_TABLE[(c ^ b) & 0xff] ^ (c >>> 8)
  return (c ^ 0xffffffff) >>> 0
}

function chunk(type, data) {
  const len = Buffer.alloc(4)
  len.writeUInt32BE(data.length)
  const body = Buffer.concat([Buffer.from(type, 'latin1'), data])
  const crc = Buffer.alloc(4)
  crc.writeUInt32BE(crc32(body))
  return Buffer.concat([len, body, crc])
}

function insideRoundedSquare(u, v, radius) {
  const cx = Math.min(Math.max(u, radius), 1 - radius)
  const cy = Math.min(Math.max(v, radius), 1 - radius)
  return (u - cx) ** 2 + (v - cy) ** 2 <= radius ** 2
}

function foreground(u, v) {
  const d = Math.hypot(u - 0.5, v - 0.5)
  return Math.abs(d - 0.3) <= 0.039 || d <= 0.11
}

// pixel returns [r, g, b, a] for one pixel of an icon.
function pixel(x, y, size, radius) {
  let bg = 0
  let fg = 0
  for (let i = 0; i < SAMPLES; i++) {
    for (let j = 0; j < SAMPLES; j++) {
      const u = (x + (i + 0.5) / SAMPLES) / size
      const v = (y + (j + 0.5) / SAMPLES) / size
      if (radius === 0 || insideRoundedSquare(u, v, radius)) {
        bg++
        if (foreground(u, v)) fg++
      }
    }
  }
  const n = SAMPLES * SAMPLES
  const t = (x + y) / (2 * size)
  const base = [37 + (124 - 37) * t, 99 + (58 - 99) * t, 235 + (237 - 235) * t] // #2563eb -> #7c3aed
  const mix = bg === 0 ? 0 : fg / bg
  const rgb = base.map((c) => Math.round(c + (255 - c) * mix))
  return [...rgb, Math.round((255 * bg) / n)]
}

function png(size, radius) {
  const raw = Buffer.alloc((size * 4 + 1) * size)
  for (let y = 0; y < size; y++) {
    const row = y * (size * 4 + 1)
    raw[row] = 0 // filter: none
    for (let x = 0; x < size; x++) {
      const [r, g, b, a] = pixel(x, y, size, radius)
      raw.set([r, g, b, a], row + 1 + x * 4)
    }
  }
  const ihdr = Buffer.alloc(13)
  ihdr.writeUInt32BE(size, 0)
  ihdr.writeUInt32BE(size, 4)
  ihdr.set([8, 6, 0, 0, 0], 8) // 8-bit RGBA, no interlace
  return Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    chunk('IHDR', ihdr),
    chunk('IDAT', deflateSync(raw, { level: 9 })),
    chunk('IEND', Buffer.alloc(0)),
  ])
}

const ICONS = [
  ['icon-192.png', 192, 0.22],
  ['icon-512.png', 512, 0.22],
  ['icon-maskable-512.png', 512, 0], // full bleed; the artwork stays inside the 40% safe zone
  ['apple-touch-icon.png', 180, 0], // iOS applies its own mask
]

mkdirSync(OUT, { recursive: true })
for (const [name, size, radius] of ICONS) writeFileSync(new URL(name, OUT), png(size, radius))
console.log(`make-icons: wrote ${ICONS.length} files to public/icons`)
