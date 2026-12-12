import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'

// This file mounts the editor with the real grid-layout-plus, to check that
// the props the editor passes are the library's own (the other editor tests
// replace the library with a stub).
vi.mock('vue-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('vue-router')>()),
  onBeforeRouteLeave: vi.fn(),
  onBeforeRouteUpdate: vi.fn(),
  useRoute: () => ({ path: '/dashboards/3', query: {} }),
  useRouter: () => ({ replace: vi.fn() }),
}))
vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
vi.mock('@/components/dashboards/widgets', async () => {
  const { defineComponent, h } = await import('vue')
  const stub = defineComponent({ props: ['options', 'title', 'height'], setup: (p) => () => h('div', { class: 'widget-body' }, String(p.title)) })
  return { WIDGET_COMPONENTS: { chart: stub, stat: stub, status_list: stub, alert_list: stub, text: stub } }
})

import { apiFetch } from '@/api/client'
import { mountOptions } from '@/test/mount'
import DashboardEditorView from './DashboardEditorView.vue'

const dashboard = {
  id: 3, name: 'Ops', owner_id: 1, owner_name: 'admin', shared: false, can_edit: true, created_at: 1, updated_at: 2,
  layout: {
    cols: 12,
    widgets: [
      { id: 'w1', type: 'text', title: 'A', x: 0, y: 0, w: 6, h: 2, options: { text: 'a' } },
      { id: 'w2', type: 'text', title: 'B', x: 6, y: 0, w: 6, h: 2, options: { text: 'b' } },
    ],
  },
}

describe('DashboardEditorView with grid-layout-plus', () => {
  beforeEach(() => {
    vi.mocked(apiFetch).mockReset()
    vi.mocked(apiFetch).mockResolvedValue(dashboard)
  })

  it('renders the widgets as grid items that can be resized only while editing', async () => {
    const options = mountOptions()
    const w = mount(DashboardEditorView, { props: { id: 3 }, global: { ...options.global, stubs: { ...options.global.stubs, WidgetOptionsForm: true } } })
    await flushPromises()
    await nextTick()
    expect(w.find('.vgl-layout').exists()).toBe(true)
    const items = () => w.findAll('.vgl-item:not(.vgl-item--placeholder)')
    expect(items().map((i) => i.find('.widget-body').text())).toEqual(['A', 'B'])
    expect(items().every((i) => i.classes('vgl-item--transform'))).toBe(true)
    expect(w.findAll('.vgl-item__resizer')).toHaveLength(0)

    await w.find('[data-action="edit"]').trigger('click')
    await flushPromises()
    expect(w.findAll('.vgl-item:not(.vgl-item--placeholder) .vgl-item__resizer')).toHaveLength(2)
    expect(items().every((i) => i.classes('vgl-item--resizable'))).toBe(true)
    w.unmount()
  })
})
