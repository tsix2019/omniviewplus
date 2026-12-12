import { enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'

// vi.mock factories are hoisted above the imports, so the fake chart must be hoisted too.
const chart = vi.hoisted(() => ({ setOption: vi.fn(), resize: vi.fn(), dispose: vi.fn() }))
vi.mock('@/charts/echarts', () => ({ echarts: { init: vi.fn(() => chart) } }))

import { themePref } from '@/composables/useTheme'
import BaseChart from './BaseChart.vue'

// A chart left mounted would redraw on the theme test's switch too.
enableAutoUnmount(afterEach)

describe('BaseChart', () => {
  beforeEach(() => {
    chart.setOption.mockClear()
    chart.resize.mockClear()
    chart.dispose.mockClear()
  })
  afterEach(() => {
    themePref.value = 'system'
    document.documentElement.style.removeProperty('--ovp-text-2')
  })

  it('renders the option, an accessible name and the data table', () => {
    const w = mount(BaseChart, {
      props: { option: { series: [] }, label: 'CPU history', table: { head: ['Time', 'cpu'], rows: [['12:00', '1%']] } },
    })
    expect(chart.setOption).toHaveBeenCalledTimes(1)
    expect(chart.setOption.mock.calls[0]![0]).toMatchObject({ series: [] })
    expect(w.find('[role="img"]').attributes('aria-label')).toBe('CPU history')
    expect(w.find('table.sr-only caption').text()).toBe('CPU history')
    expect(w.findAll('tbody td').map((c) => c.text())).toEqual(['12:00', '1%'])
  })

  it('replaces the option when it changes and disposes on unmount', async () => {
    const w = mount(BaseChart, { props: { option: { a: 1 }, label: 'x', table: { head: [], rows: [] } } })
    await w.setProps({ option: { a: 2 } })
    expect(chart.setOption).toHaveBeenLastCalledWith(expect.objectContaining({ a: 2 }), true)
    w.unmount()
    expect(chart.dispose).toHaveBeenCalledTimes(1)
  })

  it('resizes with its box and stops watching it on unmount', () => {
    let onResize: () => void = () => {}
    const observe = vi.fn()
    const disconnect = vi.fn()
    vi.stubGlobal(
      'ResizeObserver',
      class {
        constructor(cb: () => void) {
          onResize = cb
        }
        observe = observe
        disconnect = disconnect
      },
    )
    const w = mount(BaseChart, { props: { option: {}, label: 'x', table: { head: [], rows: [] } } })
    expect(observe).toHaveBeenCalledWith(w.find('[role="img"]').element)
    onResize()
    expect(chart.resize).toHaveBeenCalledTimes(1)
    w.unmount()
    expect(disconnect).toHaveBeenCalledTimes(1)
    onResize()
    expect(chart.resize).toHaveBeenCalledTimes(1)
  })

  it('redraws with the colours of the new theme when the theme changes', async () => {
    themePref.value = 'light'
    document.documentElement.style.setProperty('--ovp-text-2', 'rgb(1, 2, 3)')
    const w = mount(BaseChart, { props: { option: { a: 1 }, label: 'x', table: { head: [], rows: [] } } })
    expect(chart.setOption.mock.calls[0]![0]).toMatchObject({ a: 1, textStyle: { color: 'rgb(1, 2, 3)' } })
    document.documentElement.style.setProperty('--ovp-text-2', 'rgb(4, 5, 6)')
    themePref.value = 'dark'
    await nextTick()
    expect(chart.setOption).toHaveBeenCalledTimes(2)
    expect(chart.setOption).toHaveBeenLastCalledWith(expect.objectContaining({ a: 1, textStyle: { color: 'rgb(4, 5, 6)' } }), true)
    w.unmount()
  })
})
