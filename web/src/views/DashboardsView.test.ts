import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const push = vi.fn()
vi.mock('vue-router', async (importOriginal) => ({ ...(await importOriginal<typeof import('vue-router')>()), useRouter: () => ({ push }) }))
vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
vi.mock('@/composables/useConfirm', () => ({ confirmAction: vi.fn(async () => true) }))

import { ApiError, apiFetch } from '@/api/client'
import { mountOptions } from '@/test/mount'
import DashboardsView from './DashboardsView.vue'
import { confirmAction } from '@/composables/useConfirm'

const base = { owner_id: 1, owner_name: 'admin', layout: { cols: 12, widgets: [] }, created_at: 1, updated_at: 1790000000000 }
const items = [
  { ...base, id: 1, name: 'Servers', shared: true, can_edit: false },
  { ...base, id: 2, name: 'Mine', shared: false, can_edit: true },
]

describe('DashboardsView', () => {
  beforeEach(() => {
    push.mockReset()
    vi.mocked(confirmAction).mockReset()
    vi.mocked(confirmAction).mockResolvedValue(true)
    vi.mocked(apiFetch).mockReset()
    vi.mocked(apiFetch).mockImplementation(async (method, _path, body) => {
      if (method === 'POST') return { ...base, id: 3, can_edit: true, ...(body as object) }
      if (method === 'DELETE') return undefined
      return { items }
    })
  })

  it('lists the dashboards by name with visibility', async () => {
    const w = mount(DashboardsView, mountOptions())
    await flushPromises()
    const rows = w.findAll('tbody tr')
    expect(rows.map((r) => r.find('[data-col="name"]').text())).toEqual(['Mine', 'Servers'])
    expect(rows[1].text()).toContain('Shared')
    expect(rows[0].text()).toContain('Private')
    expect(rows[0].find('[data-action="delete"]').exists()).toBe(true)
    expect(rows[1].find('[data-action="delete"]').exists()).toBe(false)
  })

  it('creates a dashboard and opens it for editing', async () => {
    const w = mount(DashboardsView, mountOptions())
    await flushPromises()
    await w.find('[data-action="new"]').trigger('click')
    await w.find('[data-field="name"]').setValue('  Network ')
    await w.find('[data-field="shared"]').setValue(true)
    await w.find('[data-action="create"]').trigger('click')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('POST', '/api/v1/dashboards', { name: 'Network', shared: true, layout: { cols: 12, widgets: [] } })
    expect(push).toHaveBeenCalledWith({ path: '/dashboards/3', query: { edit: '1' } })
  })

  it('requires a name', async () => {
    const w = mount(DashboardsView, mountOptions())
    await flushPromises()
    await w.find('[data-action="new"]').trigger('click')
    await w.find('[data-action="create"]').trigger('click')
    expect(w.text()).toContain('Enter a name of at most 80 characters.')
    expect(apiFetch).toHaveBeenCalledTimes(1)
  })

  it('explains the limit of dashboards per user', async () => {
    vi.mocked(apiFetch).mockImplementation(async (method) => {
      if (method === 'POST') throw new ApiError(409, 'limit_reached', 'too many dashboards')
      return { items }
    })
    const w = mount(DashboardsView, mountOptions())
    await flushPromises()
    await w.find('[data-action="new"]').trigger('click')
    await w.find('[data-field="name"]').setValue('One more')
    await w.find('[data-action="create"]').trigger('click')
    await flushPromises()
    expect(w.find('[role="alert"]').text()).toBe('A user can own at most 50 dashboards.')
    expect(push).not.toHaveBeenCalled()
  })

  it('deletes after confirmation', async () => {
    const w = mount(DashboardsView, mountOptions())
    await flushPromises()
    await w.find('[data-action="delete"]').trigger('click')
    await flushPromises()
    expect(confirmAction).toHaveBeenCalledTimes(1)
    expect(apiFetch).toHaveBeenCalledWith('DELETE', '/api/v1/dashboards/2')
    expect(w.findAll('tbody tr')).toHaveLength(1)
  })

  it('keeps the dashboard when the deletion is not confirmed', async () => {
    vi.mocked(confirmAction).mockResolvedValue(false)
    const w = mount(DashboardsView, mountOptions())
    await flushPromises()
    await w.find('[data-action="delete"]').trigger('click')
    await flushPromises()
    expect(vi.mocked(apiFetch).mock.calls.some((c) => c[0] === 'DELETE')).toBe(false)
    expect(w.findAll('tbody tr')).toHaveLength(2)
  })
})
