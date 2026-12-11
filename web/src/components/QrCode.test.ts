import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import QrCode from './QrCode.vue'

describe('QrCode', () => {
  it('renders an accessible SVG sized to the matrix', () => {
    const w = mount(QrCode, { props: { text: 'otpauth://totp/OmniViewPlus:u?secret=JBSWY3DPEHPK3PXP', label: 'Setup QR code', size: 180 } })
    const svg = w.get('svg')
    expect(svg.attributes('role')).toBe('img')
    expect(svg.attributes('aria-label')).toBe('Setup QR code')
    expect(svg.attributes('width')).toBe('180')
    expect(svg.attributes('height')).toBe('180')
    const n = Number(svg.attributes('viewBox')!.split(' ')[2])
    expect(n).toBeGreaterThanOrEqual(25)
    expect(w.get('path').attributes('d')).toMatch(/^M\d+ \d+h1v1h-1z/)
    expect(w.get('path').attributes('fill')).toBe('#000')
    expect(w.get('rect').attributes('fill')).toBe('#fff')
  })

  it('defaults to 200 pixels and redraws when the text changes', async () => {
    const w = mount(QrCode, { props: { text: 'a', label: 'QR' } })
    expect(w.get('svg').attributes('width')).toBe('200')
    const before = w.get('path').attributes('d')
    await w.setProps({ text: 'otpauth://totp/x?secret=ABC' })
    expect(w.get('path').attributes('d')).not.toBe(before)
  })
})
