import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { mountOptions } from '@/test/mount'

const instance = { setOption: vi.fn(), resize: vi.fn(), dispose: vi.fn() }
vi.mock('@/charts/echarts', () => ({ echarts: { init: vi.fn(() => instance) } }))

const { default: MetricChart } = await import('./MetricChart.vue')
const { echarts } = await import('@/charts/echarts')

describe('MetricChart', () => {
  it('renders through ECharts with an accessible label and a data table', () => {
    const w = mount(MetricChart, {
      ...mountOptions(),
      props: { title: 'CPU', unit: 'percent', yMax: 100, series: [{ name: 'cpu', points: [[1_790_000_000_000, 12.5]] }] },
    })
    expect(echarts.init).toHaveBeenCalledTimes(1)
    expect(instance.setOption).toHaveBeenCalled()
    expect(w.find('[role="img"]').attributes('aria-label')).toBe('CPU. cpu: latest 12.5%, max 12.5%.')
    expect(w.find('details table tbody').text()).toContain('12.5%')
    w.unmount()
    expect(instance.dispose).toHaveBeenCalled()
  })

  it('shows "Not supported" instead of a chart', () => {
    vi.mocked(echarts.init).mockClear()
    const w = mount(MetricChart, { ...mountOptions(), props: { title: 'Load', unit: 'number', series: [], unsupported: true } })
    expect(w.text()).toContain('Not supported')
    expect(echarts.init).not.toHaveBeenCalled()
  })

  it('shows the empty state without points', () => {
    const w = mount(MetricChart, { ...mountOptions(), props: { title: 'Load', unit: 'number', series: [{ name: 'a', points: [] }] } })
    expect(w.text()).toContain('No data')
  })
})
