import { mount } from '@vue/test-utils'
import { nextTick } from 'vue'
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

  it('shows a notice instead of a chart', () => {
    vi.mocked(echarts.init).mockClear()
    const w = mount(MetricChart, { ...mountOptions(), props: { title: 'Cores', unit: 'percent', series: [{ name: 'a', points: [[1, 1]] }], notice: 'Too many' } })
    expect(w.find('.chart__state').text()).toBe('Too many')
    expect(echarts.init).not.toHaveBeenCalled()
  })

  it('shows the empty state without points', () => {
    const w = mount(MetricChart, { ...mountOptions(), props: { title: 'Load', unit: 'number', series: [{ name: 'a', points: [] }] } })
    expect(w.text()).toContain('No data')
  })

  it('watches the size of a chart that starts empty and gets data later', async () => {
    const observed: Element[] = []
    const unobserved: Element[] = []
    let onResize: (() => void) | null = null
    vi.stubGlobal(
      'ResizeObserver',
      class {
        constructor(cb: () => void) {
          onResize = cb
        }
        observe(el: Element) {
          observed.push(el)
        }
        unobserve(el: Element) {
          unobserved.push(el)
        }
        disconnect() {}
      },
    )
    const frames: FrameRequestCallback[] = []
    vi.stubGlobal('requestAnimationFrame', (cb: FrameRequestCallback) => frames.push(cb))
    const cancel = vi.fn()
    vi.stubGlobal('cancelAnimationFrame', cancel)

    const w = mount(MetricChart, { ...mountOptions(), props: { title: 'CPU', unit: 'percent', series: [] } })
    expect(observed).toHaveLength(0)
    await w.setProps({ series: [{ name: 'cpu', points: [[1_790_000_000_000, 1]] }] })
    await nextTick()
    const canvas = w.get('[role="img"]').element
    expect(observed).toEqual([canvas])
    for (const f of frames.splice(0)) f(0)
    instance.resize.mockClear()
    onResize!()
    expect(instance.resize).toHaveBeenCalledTimes(1)

    // Back to empty: the old canvas is no longer watched.
    await w.setProps({ series: [] })
    await nextTick()
    expect(unobserved).toEqual([canvas])

    // A render still waiting for its frame is cancelled on unmount.
    await w.setProps({ series: [{ name: 'cpu', points: [[1_790_000_000_000, 2]] }] })
    w.unmount()
    expect(cancel).toHaveBeenCalled()
  })
})
