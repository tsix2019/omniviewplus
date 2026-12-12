import { mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

// vi.mock factories are hoisted above the imports, so the fake chart must be hoisted too.
const chart = vi.hoisted(() => ({ setOption: vi.fn(), resize: vi.fn(), dispose: vi.fn() }))
vi.mock('@/charts/echarts', () => ({ echarts: { init: vi.fn(() => chart) } }))

import BaseChart from './BaseChart.vue'

describe('BaseChart', () => {
  beforeEach(() => {
    chart.setOption.mockClear()
    chart.dispose.mockClear()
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
})
