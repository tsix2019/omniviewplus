import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const nav = vi.hoisted(() => ({ replace: vi.fn(), route: { path: '/dashboards/3', query: {} as Record<string, string> } }))
vi.mock('vue-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('vue-router')>()),
  onBeforeRouteLeave: vi.fn(),
  onBeforeRouteUpdate: vi.fn(),
  useRoute: () => nav.route,
  useRouter: () => ({ replace: nav.replace }),
}))
vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
vi.mock('@/composables/useConfirm', () => ({ confirmAction: vi.fn(async () => true) }))
vi.mock('grid-layout-plus', async () => {
  const { defineComponent, h } = await import('vue')
  return {
    GridLayout: defineComponent({
      name: 'GridLayout',
      props: ['layout', 'colNum', 'rowHeight', 'isDraggable', 'isResizable', 'verticalCompact', 'useCssTransforms'],
      emits: ['update:layout'],
      setup: (_, { slots }) => () => h('div', { class: 'grid' }, slots.default?.()),
    }),
    GridItem: defineComponent({
      name: 'GridItem',
      props: ['i', 'x', 'y', 'w', 'h', 'minH'],
      emits: ['moved', 'resized'],
      setup: (props, { slots }) => () => h('div', { class: 'cell', 'data-i': props.i }, slots.default?.()),
    }),
  }
})
vi.mock('@/components/dashboards/widgets', async () => {
  const { defineComponent, h } = await import('vue')
  const stub = defineComponent({ props: ['options', 'title', 'height'], setup: (p) => () => h('div', { class: 'widget-body', 'data-height': p.height }, String(p.title)) })
  return { WIDGET_COMPONENTS: { chart: stub, stat: stub, status_list: stub, alert_list: stub, text: stub } }
})

import { onBeforeRouteLeave, onBeforeRouteUpdate } from 'vue-router'
import { ApiError, apiFetch } from '@/api/client'
import { toasts } from '@/components/toast'
import { mountOptions } from '@/test/mount'
import DashboardEditorView from './DashboardEditorView.vue'
import { confirmAction } from '@/composables/useConfirm'

const dashboard = {
  id: 3, name: 'Ops', owner_id: 1, owner_name: 'admin', shared: false, can_edit: true, created_at: 1, updated_at: 2,
  layout: {
    cols: 12,
    widgets: [
      { id: 'w1', type: 'chart', title: 'CPU', x: 0, y: 0, w: 6, h: 4, options: { devices: [1], metric: 'cpu.usage', label: '', range: '24h', stat: 'avg' } },
      { id: 'w2', type: 'text', title: 'Notes', x: 6, y: 0, w: 4, h: 2, options: { text: 'note' } },
    ],
  },
}

async function mountEditor(props: { id: number; startEditing?: boolean } = { id: 3 }) {
  const options = mountOptions()
  const w = mount(DashboardEditorView, { props, global: { ...options.global, stubs: { ...options.global.stubs, WidgetOptionsForm: true } } })
  await flushPromises()
  return w
}

// leaveGuard is the guard the editor registered last with onBeforeRouteLeave.
function leaveGuard(): () => Promise<boolean> {
  return vi.mocked(onBeforeRouteLeave).mock.calls.at(-1)![0] as unknown as () => Promise<boolean>
}

describe('DashboardEditorView', () => {
  beforeEach(() => {
    nav.replace.mockReset()
    nav.route.query = {}
    vi.mocked(confirmAction).mockReset()
    vi.mocked(confirmAction).mockResolvedValue(true)
    vi.mocked(apiFetch).mockReset()
    vi.mocked(apiFetch).mockImplementation(async (method, _path, body) => (method === 'PUT' ? { ...dashboard, ...(body as object), updated_at: 9 } : dashboard))
  })

  it('shows the widgets in a fixed grid', async () => {
    const w = await mountEditor()
    expect(apiFetch).toHaveBeenCalledWith('GET', '/api/v1/dashboards/3')
    expect(w.findAll('.cell').map((c) => c.attributes('data-i'))).toEqual(['w1', 'w2'])
    const grid = w.findComponent({ name: 'GridLayout' })
    expect(grid.props()).toMatchObject({ colNum: 12, rowHeight: 60, isDraggable: false, isResizable: false })
    expect(w.find('[data-action="edit"]').exists()).toBe(true)
    // h × 60 + (h − 1) × 10 − 64: the frame header (40) and its padding (24).
    expect(w.findAll('.widget-body').map((b) => b.attributes('data-height'))).toEqual(['206', '66'])
    // A chart needs three rows to draw its 120 px without scrolling.
    expect(w.findAllComponents({ name: 'GridItem' }).map((c) => c.props('minH'))).toEqual([3, 1])
  })

  it('gives an untitled widget the header room unless it is being edited', async () => {
    const untitled = { ...dashboard, layout: { cols: 12, widgets: [dashboard.layout.widgets[0], { ...dashboard.layout.widgets[1], title: '' }] } }
    vi.mocked(apiFetch).mockResolvedValue(untitled)
    const w = await mountEditor()
    const heights = () => w.findAll('.widget-body').map((b) => b.attributes('data-height'))
    // h × 60 + (h − 1) × 10 − 24: only the frame padding when no header shows.
    expect(heights()).toEqual(['206', '106'])
    await w.find('[data-action="edit"]').trigger('click')
    expect(heights()).toEqual(['206', '66'])
  })

  it('gives untitled stacked widgets the header room too', async () => {
    vi.stubGlobal('matchMedia', (q: string) => ({ matches: q.includes('max-width'), media: q, addEventListener: () => {}, removeEventListener: () => {} }))
    vi.mocked(apiFetch).mockResolvedValue({ ...dashboard, layout: { cols: 12, widgets: [{ ...dashboard.layout.widgets[1], title: '' }] } })
    const w = await mountEditor()
    expect(w.find('.widget-body').attributes('data-height')).toBe('106')
    expect(w.find('.dash-stack > div').attributes('style')).toBe('height: 130px;')
  })

  it('is read-only without can_edit', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ ...dashboard, shared: true, can_edit: false })
    const w = await mountEditor({ id: 3, startEditing: true })
    expect(w.find('[data-action="edit"]').exists()).toBe(false)
    expect(w.find('[data-action="save"]').exists()).toBe(false)
    expect(w.find('[data-action="configure"]').exists()).toBe(false)
    expect(w.find('[data-action="remove-widget"]').exists()).toBe(false)
    expect(w.findComponent({ name: 'GridLayout' }).props('isDraggable')).toBe(false)
    expect(w.text()).toContain('Only the owner or an admin can change this dashboard.')
  })

  it('adds a widget, opens its settings and saves the layout', async () => {
    const w = await mountEditor()
    await w.find('[data-action="edit"]').trigger('click')
    expect(w.findComponent({ name: 'GridLayout' }).props('isDraggable')).toBe(true)
    await w.find('[data-field="addType"]').setValue('text')
    await w.find('[data-action="add"]').trigger('click')
    const form = w.findComponent({ name: 'WidgetOptionsForm' })
    expect(form.props('open')).toBe(true)
    expect((form.props('widget') as { id: string }).id).toBe('w3')
    await w.find('[data-field="name"]').setValue('Ops 2')
    await w.find('[data-action="save"]').trigger('click')
    await flushPromises()
    const put = vi.mocked(apiFetch).mock.calls.find((c) => c[0] === 'PUT')
    expect(put?.[1]).toBe('/api/v1/dashboards/3')
    expect(put?.[2]).toEqual({
      name: 'Ops 2',
      shared: false,
      layout: { cols: 12, widgets: [...dashboard.layout.widgets, { id: 'w3', type: 'text', title: '', x: 0, y: 4, w: 4, h: 2, options: { text: '' } }] },
    })
    expect(w.findComponent({ name: 'GridLayout' }).props('isDraggable')).toBe(false)
  })

  it('takes the settings of a widget from the options form', async () => {
    const w = await mountEditor({ id: 3, startEditing: true })
    await w.findAll('[data-action="configure"]')[1].trigger('click')
    const form = w.findComponent({ name: 'WidgetOptionsForm' })
    expect((form.props('widget') as { id: string }).id).toBe('w2')
    form.vm.$emit('save', { ...dashboard.layout.widgets[1], title: 'Plan', options: { text: 'line 1\nline 2' } })
    await w.find('[data-action="save"]').trigger('click')
    await flushPromises()
    const put = vi.mocked(apiFetch).mock.calls.find((c) => c[0] === 'PUT')
    expect((put?.[2] as { layout: { widgets: Array<{ title: string; options: unknown }> } }).layout.widgets[1]).toMatchObject({ title: 'Plan', options: { text: 'line 1\nline 2' } })
  })

  it('refuses to save an incomplete widget', async () => {
    const w = await mountEditor({ id: 3, startEditing: true })
    await w.find('[data-field="addType"]').setValue('chart')
    await w.find('[data-action="add"]').trigger('click')
    // Break the titled chart too.
    await w.findAll('[data-action="configure"]')[0].trigger('click')
    const form = w.findComponent({ name: 'WidgetOptionsForm' })
    form.vm.$emit('save', { ...dashboard.layout.widgets[0], options: { ...dashboard.layout.widgets[0].options, devices: [] } })
    await w.find('[data-action="save"]').trigger('click')
    await flushPromises()
    expect(w.findAll('[role="alert"] li').map((li) => li.text())).toEqual([
      'CPU: Choose at least one device.',
      'Chart at row 5, column 1: Choose at least one device.',
    ])
    expect(vi.mocked(apiFetch).mock.calls.some((c) => c[0] === 'PUT')).toBe(false)
  })

  it('removes a widget after confirmation', async () => {
    const w = await mountEditor({ id: 3, startEditing: true })
    await w.findAll('[data-action="remove-widget"]')[0].trigger('click')
    await flushPromises()
    expect(w.findAll('.cell').map((c) => c.attributes('data-i'))).toEqual(['w2'])
  })

  it('asks before leaving with unsaved changes', async () => {
    const w = await mountEditor({ id: 3, startEditing: true })
    expect(await leaveGuard()()).toBe(true)
    expect(confirmAction).not.toHaveBeenCalled()
    await w.find('[data-field="name"]').setValue('Changed')
    vi.mocked(confirmAction).mockResolvedValue(false)
    expect(await leaveGuard()()).toBe(false)
    expect(confirmAction).toHaveBeenCalledTimes(1)
  })

  it('guards a switch to another dashboard the same way', async () => {
    const w = await mountEditor({ id: 3, startEditing: true })
    const guard = vi.mocked(onBeforeRouteUpdate).mock.calls.at(-1)![0] as unknown as () => Promise<boolean>
    expect(await guard()).toBe(true)
    await w.find('[data-field="shared"]').setValue(true)
    vi.mocked(confirmAction).mockResolvedValue(false)
    expect(await guard()).toBe(false)
    expect(confirmAction).toHaveBeenCalledTimes(1)
  })

  it('asks the browser to confirm closing the tab only with unsaved changes', async () => {
    const added = vi.spyOn(window, 'addEventListener')
    const removed = vi.spyOn(window, 'removeEventListener')
    const w = await mountEditor({ id: 3, startEditing: true })
    const handler = added.mock.calls.find((c) => c[0] === 'beforeunload')![1] as (e: BeforeUnloadEvent) => void
    const event = () => ({ preventDefault: vi.fn(), returnValue: undefined as unknown }) as unknown as BeforeUnloadEvent & { preventDefault: ReturnType<typeof vi.fn> }
    const clean = event()
    handler(clean)
    expect(clean.preventDefault).not.toHaveBeenCalled()
    expect(clean.returnValue).toBeUndefined()
    await w.find('[data-field="name"]').setValue('Changed')
    const dirty = event()
    handler(dirty)
    expect(dirty.preventDefault).toHaveBeenCalled()
    expect(dirty.returnValue).toBe('')
    w.unmount()
    expect(removed).toHaveBeenCalledWith('beforeunload', handler)
  })

  it('restores the saved dashboard on Cancel and drops ?edit=1', async () => {
    nav.route.query = { edit: '1', other: 'x' }
    const w = await mountEditor({ id: 3, startEditing: true })
    await w.find('[data-field="name"]').setValue('Changed')
    await w.findAll('[data-action="remove-widget"]')[0].trigger('click')
    await flushPromises()
    expect(w.findAll('.cell')).toHaveLength(1)
    await w.find('[data-action="cancel"]').trigger('click')
    expect(w.find('h1').text()).toBe('Ops')
    expect(w.findAll('.cell').map((c) => c.attributes('data-i'))).toEqual(['w1', 'w2'])
    expect(w.findComponent({ name: 'GridLayout' }).props('isDraggable')).toBe(false)
    expect(vi.mocked(apiFetch).mock.calls.some((c) => c[0] === 'PUT')).toBe(false)
    expect(nav.replace).toHaveBeenCalledWith({ query: { other: 'x' } })
    expect(await leaveGuard()()).toBe(true)
  })

  it('drops ?edit=1 after saving', async () => {
    nav.route.query = { edit: '1' }
    const w = await mountEditor({ id: 3, startEditing: true })
    await w.find('[data-action="save"]').trigger('click')
    await flushPromises()
    expect(nav.replace).toHaveBeenCalledWith({ query: {} })
  })

  it('leaves the address alone when it has no edit flag', async () => {
    const w = await mountEditor()
    await w.find('[data-action="edit"]').trigger('click')
    await w.find('[data-action="cancel"]').trigger('click')
    expect(nav.replace).not.toHaveBeenCalled()
  })

  it('marks a dragged or resized widget as a change', async () => {
    const w = await mountEditor({ id: 3, startEditing: true })
    w.findAllComponents({ name: 'GridItem' })[0].vm.$emit('moved', 'w1', 2, 0)
    vi.mocked(confirmAction).mockResolvedValue(false)
    expect(await leaveGuard()()).toBe(false)
  })

  it('stays in edit mode and says why when the hub refuses the save', async () => {
    const w = await mountEditor({ id: 3, startEditing: true })
    vi.mocked(apiFetch).mockRejectedValueOnce(new ApiError(400, 'bad_request', 'widget w1: x + w exceeds cols'))
    await w.find('[data-action="save"]').trigger('click')
    await flushPromises()
    expect(w.findComponent({ name: 'GridLayout' }).props('isDraggable')).toBe(true)
    expect(toasts.at(-1)?.message).toBe('The request was not accepted: widget w1: x + w exceeds cols')
  })

  it('loads another dashboard when the id changes', async () => {
    const w = await mountEditor()
    vi.mocked(apiFetch).mockResolvedValue({ ...dashboard, id: 4, name: 'Other', layout: { cols: 12, widgets: [] } })
    await w.setProps({ id: 4 })
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('GET', '/api/v1/dashboards/4')
    expect(w.find('h1').text()).toBe('Other')
    expect(w.text()).toContain('This dashboard has no widgets yet.')
  })

  it('stacks the widgets on a narrow screen and offers no editing', async () => {
    vi.stubGlobal('matchMedia', (q: string) => ({ matches: q.includes('max-width'), media: q, addEventListener: () => {}, removeEventListener: () => {} }))
    const narrow = { ...dashboard, layout: { cols: 12, widgets: [dashboard.layout.widgets[1], { ...dashboard.layout.widgets[0], y: 2 }] } }
    vi.mocked(apiFetch).mockResolvedValue(narrow)
    const w = await mountEditor({ id: 3, startEditing: true })
    expect(w.findComponent({ name: 'GridLayout' }).exists()).toBe(false)
    expect(w.findAll('.widget-body').map((b) => b.text())).toEqual(['Notes', 'CPU'])
    // Each stacked frame is as tall as its grid cell would be.
    expect(w.findAll('.dash-stack > div').map((d) => d.attributes('style'))).toEqual(['height: 130px;', 'height: 270px;'])
    expect(w.find('[data-action="edit"]').exists()).toBe(false)
    expect(w.text()).toContain('Editing needs a wider screen.')
  })

  it('says when the dashboard is not available', async () => {
    vi.mocked(apiFetch).mockRejectedValue(new ApiError(404, 'not_found', 'no such dashboard'))
    const w = await mountEditor()
    expect(w.text()).toContain('This dashboard does not exist or is not shared with you.')
    expect(w.find('[data-action="edit"]').exists()).toBe(false)
  })
})
