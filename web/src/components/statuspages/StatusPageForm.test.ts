import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import { ApiError, apiFetch } from '@/api/client'
import type { StatusPage } from '@/models/statusPages'
import { useOverviewStore } from '@/stores/overview'
import { useProbesStore } from '@/stores/probes'
import { mountOptions } from '@/test/mount'
import StatusPageForm from './StatusPageForm.vue'

const probes = [
  { id: 9, name: 'website', kind: 'http', runner: 'hub', device_id: null },
  { id: 10, name: 'ssh', kind: 'tcp', runner: 'agent', device_id: 5 },
]

// The view loads the device and probe lists once; the form only reads them.
async function mountForm(props: { open: boolean; page: StatusPage | null }, loadProbes = true) {
  const options = mountOptions()
  await useOverviewStore().ensureLoaded()
  if (loadProbes) await useProbesStore().loadAll()
  const w = mount(StatusPageForm, { props, ...options })
  await flushPromises()
  return w
}

function posts(): unknown[][] {
  return vi.mocked(apiFetch).mock.calls.filter((c) => c[0] === 'POST' || c[0] === 'PUT')
}

describe('StatusPageForm', () => {
  beforeEach(() => {
    vi.mocked(apiFetch).mockReset()
    vi.mocked(apiFetch).mockImplementation(async (method, path, body) => {
      if (path === '/api/v1/overview') return { summary: {}, groups: [], devices: [{ id: 5, name: 'db-prod-01.internal', group: '' }] }
      if (path.startsWith('/api/v1/probes')) return { items: probes }
      if (method === 'POST') return { id: 1, created_at: 1, updated_at: 1, ...(body as object) }
      if (method === 'PUT') return { id: 3, created_at: 1, updated_at: 2, ...(body as object) }
      throw new Error(`unexpected ${method} ${path}`)
    })
  })

  it('creates a page with ordered items and public names', async () => {
    const w = await mountForm({ open: true, page: null })
    expect(w.text()).toContain('The public page only shows the public names')
    await w.find('[data-field="title"]').setValue('Example Status')
    expect((w.find('[data-field="slug"]').element as HTMLInputElement).value).toBe('example-status')
    await w.find('[data-action="add-device"]').trigger('click')
    await w.find('[data-item="0"] [data-field="target"]').setValue('5')
    await w.find('[data-item="0"] [data-field="itemName"]').setValue('Public API')
    expect((w.find('[data-item="0"] [data-field="itemName"]').element as HTMLInputElement).value).toBe('Public API')
    await w.find('[data-action="add-heading"]').trigger('click')
    await w.find('[data-item="1"] [data-field="itemName"]').setValue('Core')
    await w.find('[data-item="1"] [data-action="up"]').trigger('click')
    await w.find('[data-field="published"]').setValue(true)
    await w.find('[data-action="save"]').trigger('click')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('POST', '/api/v1/status-pages', {
      slug: 'example-status', title: 'Example Status', description: '', domain: '', published: true, theme: 'auto',
      items: [{ type: 'heading', id: 0, name: 'Core' }, { type: 'device', id: 5, name: 'Public API' }],
    })
    expect(w.emitted('saved')).toHaveLength(1)
    expect(w.emitted('update:open')).toEqual([[false]])
  })

  it('stops deriving the slug once the slug was edited', async () => {
    const w = await mountForm({ open: true, page: null })
    await w.find('[data-field="slug"]').setValue('own')
    await w.find('[data-field="title"]').setValue('Example Status')
    expect((w.find('[data-field="slug"]').element as HTMLInputElement).value).toBe('own')
  })

  it('does not copy the device name into the public name', async () => {
    const w = await mountForm({ open: true, page: null })
    await w.find('[data-action="add-device"]').trigger('click')
    await w.find('[data-item="0"] [data-field="target"]').setValue('5')
    expect((w.find('[data-item="0"] [data-field="itemName"]').element as HTMLInputElement).value).toBe('')
  })

  it('offers hub probes and names agent probes with their device', async () => {
    const w = await mountForm({ open: true, page: null })
    await w.find('[data-action="add-probe"]').trigger('click')
    const labels = w.findAll('[data-item="0"] [data-field="target"] option').map((o) => o.text())
    expect(labels).toEqual(['Choose…', 'Hub / website', 'db-prod-01.internal / ssh'])
    await w.find('[data-item="0"] [data-field="target"]').setValue('9')
    await w.find('[data-item="0"] [data-field="itemName"]').setValue('Website')
    await w.find('[data-field="title"]').setValue('Main')
    await w.find('[data-action="save"]').trigger('click')
    await flushPromises()
    expect(posts()[0]![2]).toMatchObject({ items: [{ type: 'probe', id: 9, name: 'Website' }] })
  })

  it('edits a page and keeps its slug and an item whose target is not listed', async () => {
    const page: StatusPage = {
      id: 3, slug: 'main', title: 'Main', description: 'Line 1\nLine 2', domain: 'status.example.com', published: true, theme: 'dark',
      items: [{ type: 'device', id: 44, name: 'Gone' }], created_at: 1, updated_at: 1,
    }
    const w = await mountForm({ open: true, page })
    expect(w.text()).toContain('Edit status page')
    const options = w.findAll('[data-item="0"] [data-field="target"] option').map((o) => o.text())
    expect(options).toContain('#44')
    await w.find('[data-field="title"]').setValue('Renamed')
    expect((w.find('[data-field="slug"]').element as HTMLInputElement).value).toBe('main')
    await w.find('[data-action="save"]').trigger('click')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('PUT', '/api/v1/status-pages/3', {
      slug: 'main', title: 'Renamed', description: 'Line 1\nLine 2', domain: 'status.example.com', published: true, theme: 'dark',
      items: [{ type: 'device', id: 44, name: 'Gone' }],
    })
  })

  it('shows validation errors', async () => {
    const w = await mountForm({ open: true, page: null })
    await w.find('[data-field="title"]').setValue('Main')
    await w.find('[data-action="add-probe"]').trigger('click')
    await w.find('[data-action="save"]').trigger('click')
    expect(w.text()).toContain('Every item needs a public name.')
    expect(w.text()).toContain('Choose what every device or probe item shows.')
    expect(posts()).toEqual([])
  })

  it('normalises the custom domain and refuses IP addresses', async () => {
    const w = await mountForm({ open: true, page: null })
    await w.find('[data-field="title"]').setValue('Main')
    await w.find('[data-field="domain"]').setValue('10.0.0.1')
    await w.find('[data-action="save"]').trigger('click')
    expect(w.text()).toContain('Enter a host name only')
    expect(posts()).toEqual([])
    await w.find('[data-field="domain"]').setValue(` ${window.location.hostname.toUpperCase()}.example.com. `)
    await w.find('[data-action="save"]').trigger('click')
    await flushPromises()
    expect(posts()[0]![2]).toMatchObject({ domain: `${window.location.hostname}.example.com` })
  })

  it('explains a taken address and the page limit', async () => {
    const w = await mountForm({ open: true, page: null })
    await w.find('[data-field="title"]').setValue('Main')
    vi.mocked(apiFetch).mockRejectedValueOnce(new ApiError(409, 'conflict', 'slug is already in use'))
    await w.find('[data-action="save"]').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('Another status page already uses this address or custom domain.')
    vi.mocked(apiFetch).mockRejectedValueOnce(new ApiError(409, 'limit_reached', 'at most 50 status pages'))
    await w.find('[data-action="save"]').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('There can be at most 50 status pages.')
    // A device deleted while the form was open: the hub names the item.
    vi.mocked(apiFetch).mockRejectedValueOnce(new ApiError(400, 'bad_request', 'items[0]: device 5 does not exist'))
    await w.find('[data-action="save"]').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('items[0]: device 5 does not exist')
    expect(w.emitted('saved')).toBeUndefined()
  })

  it('says when the probe list could not be loaded', async () => {
    vi.mocked(apiFetch).mockImplementation(async (_method, path) => {
      if (path === '/api/v1/overview') return { summary: {}, groups: [], devices: [] }
      throw new ApiError(500, 'internal', 'boom')
    })
    const w = await mountForm({ open: true, page: null })
    expect(w.find('.p2-hint').exists()).toBe(true)
  })
})
