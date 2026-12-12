import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
vi.mock('@/composables/useConfirm', () => ({ confirmAction: vi.fn(async () => true) }))

import { apiFetch } from '@/api/client'
import type { StatusPage } from '@/models/statusPages'
import { mountOptions } from '@/test/mount'
import StatusPagesView from './StatusPagesView.vue'
import { confirmAction } from '@/composables/useConfirm'

const pages: StatusPage[] = [
  { id: 1, slug: 'main', title: 'Main', description: '', domain: 'status.example.com', published: true, items: [{ type: 'heading', id: 0, name: 'Core' }], theme: 'auto', created_at: 1, updated_at: 1 },
  { id: 2, slug: 'draft', title: 'Draft', description: '', domain: '', published: false, items: [], theme: 'auto', created_at: 1, updated_at: 1 },
]

let listed: StatusPage[] = pages

async function mountView() {
  const options = mountOptions()
  const w = mount(StatusPagesView, { global: { ...options.global, stubs: { ...options.global.stubs, StatusPageForm: true, IncidentsPanel: true } } })
  await flushPromises()
  return w
}

describe('StatusPagesView', () => {
  beforeEach(() => {
    listed = pages
    vi.mocked(apiFetch).mockReset()
    vi.mocked(apiFetch).mockImplementation(async (method, path) => {
      if (path === '/api/v1/overview') return { summary: {}, groups: [], devices: [] }
      if (path.startsWith('/api/v1/probes')) return { items: [] }
      if (method === 'DELETE') return undefined
      return { items: listed, next_cursor: null }
    })
  })

  it('loads the pages, the devices and the probes once', async () => {
    await mountView()
    const paths = vi.mocked(apiFetch).mock.calls.map((c) => c[1])
    expect(paths.filter((p) => p === '/api/v1/status-pages')).toHaveLength(1)
    expect(paths.filter((p) => p === '/api/v1/overview')).toHaveLength(1)
    expect(paths.filter((p) => String(p).startsWith('/api/v1/probes'))).toHaveLength(1)
  })

  it('lists the pages with a full-page public link for published pages only', async () => {
    const w = await mountView()
    expect(w.find('h2').text()).toBe('Status pages')
    const rows = w.findAll('tbody tr')
    expect(rows).toHaveLength(2)
    const link = rows[1]!.find('a[data-public]')
    expect(link.attributes('href')).toBe('/status/main')
    expect(link.attributes('target')).toBe('_blank')
    expect(link.attributes('rel')).toContain('noopener')
    expect(rows[1]!.text()).toContain('Published')
    expect(rows[1]!.text()).toContain('status.example.com')
    // A draft answers 404 to everyone: its address is shown, not linked.
    expect(rows[0]!.find('a').exists()).toBe(false)
    expect(rows[0]!.text()).toContain('/status/draft')
    expect(rows[0]!.text()).toContain('Draft')
  })

  it('opens the form and the incidents panel', async () => {
    const w = await mountView()
    await w.find('[data-action="new"]').trigger('click')
    const form = w.findComponent({ name: 'StatusPageForm' })
    expect(form.props()).toMatchObject({ open: true, page: null })
    await w.findAll('[data-action="edit"]')[1]!.trigger('click')
    expect((form.props('page') as StatusPage).id).toBe(1)
    await w.findAll('[data-action="incidents"]')[1]!.trigger('click')
    expect((w.findComponent({ name: 'IncidentsPanel' }).props('page') as StatusPage).id).toBe(1)
  })

  it('stops offering new pages at the limit of 50', async () => {
    listed = Array.from({ length: 50 }, (_, i) => ({ ...pages[1]!, id: i + 1, slug: `p${i}`, title: `Page ${String(i).padStart(2, '0')}` }))
    const w = await mountView()
    expect(w.find('[data-action="new"]').attributes('disabled')).toBeDefined()
    expect(w.text()).toContain('There can be at most 50 status pages.')
  })

  it('deletes after confirmation', async () => {
    vi.mocked(confirmAction).mockResolvedValue(true)
    const w = await mountView()
    await w.findAll('[data-action="incidents"]')[0]!.trigger('click')
    await w.findAll('[data-action="delete"]')[0]!.trigger('click')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('DELETE', '/api/v1/status-pages/2')
    expect(w.findAll('tbody tr')).toHaveLength(1)
    expect(w.findComponent({ name: 'IncidentsPanel' }).exists()).toBe(false)
  })
})
