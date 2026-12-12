import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
vi.mock('@/composables/useConfirm', () => ({ confirmAction: vi.fn(async () => true) }))

import type { StatusIncident, StatusPage } from '@/models/statusPages'
import { ApiError, apiFetch } from '@/api/client'
import { toasts } from '@/components/toast'
import en from '@/i18n/en.json'
import { mountOptions } from '@/test/mount'
import IncidentsPanel from './IncidentsPanel.vue'
import { confirmAction } from '@/composables/useConfirm'

const page: StatusPage = { id: 1, slug: 'main', title: 'Main', description: '', domain: '', published: true, items: [], theme: 'auto', created_at: 1, updated_at: 1 }
const incident: StatusIncident = { id: 7, page_id: 1, title: 'Database outage', status: 'investigating', body: 'Looking into it.', created_at: 1790000000000, updated_at: 1790000000000 }

describe('IncidentsPanel', () => {
  beforeEach(() => {
    vi.mocked(apiFetch).mockReset()
    vi.mocked(apiFetch).mockImplementation(async (method, _path, body) => {
      if (method === 'GET') return { items: [incident], next_cursor: null }
      if (method === 'DELETE') return undefined
      return { ...incident, id: method === 'POST' ? 8 : 7, ...(body as object) }
    })
  })

  it('lists the incidents of the page', async () => {
    const w = mount(IncidentsPanel, { props: { page }, ...mountOptions() })
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('GET', '/api/v1/status-pages/1/incidents?limit=50')
    expect(w.find('[data-incident="7"]').text()).toContain('Database outage')
    expect(w.find('[data-incident="7"]').text()).toContain('Investigating')
    expect(w.text()).not.toContain('Showing the 50 most recent incidents.')
  })

  it('shows the text as plain text and keeps its line breaks', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ items: [{ ...incident, title: '<i>x</i>', body: '<b>bold</b>\nsecond line' }], next_cursor: null })
    const w = mount(IncidentsPanel, { props: { page }, ...mountOptions() })
    await flushPromises()
    const row = w.find('[data-incident="7"]')
    expect(row.find('b').exists()).toBe(false)
    expect(row.find('i').exists()).toBe(false)
    expect(row.find('.sp-body').text()).toContain('<b>bold</b>')
    expect(row.find('.sp-body').element.textContent).toBe('<b>bold</b>\nsecond line')
  })

  it('loads older incidents on request and appends them', async () => {
    vi.mocked(apiFetch).mockResolvedValueOnce({ items: [incident], next_cursor: '7' })
    const w = mount(IncidentsPanel, { props: { page }, ...mountOptions() })
    await flushPromises()
    vi.mocked(apiFetch).mockResolvedValueOnce({ items: [{ ...incident, id: 3, title: 'Old outage' }], next_cursor: null })
    await w.find('[data-action="older"]').trigger('click')
    await flushPromises()
    expect(apiFetch).toHaveBeenLastCalledWith('GET', '/api/v1/status-pages/1/incidents?limit=50&cursor=7')
    expect(w.findAll('[data-incident]').map((r) => r.attributes('data-incident'))).toEqual(['7', '3'])
    expect(w.find('[data-action="older"]').exists()).toBe(false)
  })

  it('offers no older incidents on the last page', async () => {
    const w = mount(IncidentsPanel, { props: { page }, ...mountOptions() })
    await flushPromises()
    expect(w.find('[data-action="older"]').exists()).toBe(false)
  })

  it('reports a failed load of older incidents', async () => {
    vi.mocked(apiFetch).mockResolvedValueOnce({ items: [incident], next_cursor: '7' })
    const w = mount(IncidentsPanel, { props: { page }, ...mountOptions() })
    await flushPromises()
    vi.mocked(apiFetch).mockRejectedValueOnce(new ApiError(500, 'internal', 'boom'))
    await w.find('[data-action="older"]').trigger('click')
    await flushPromises()
    expect(toasts.some((t) => t.kind === 'error' && t.message === en.errors.internal)).toBe(true)
    expect(w.find('[data-incident="7"]').exists()).toBe(true)
    expect(w.find('[data-action="older"]').exists()).toBe(true)
  })

  it('posts a new incident', async () => {
    const w = mount(IncidentsPanel, { props: { page }, ...mountOptions() })
    await flushPromises()
    await w.find('[data-field="incidentTitle"]').setValue('Slow API')
    await w.find('[data-field="incidentStatus"]').setValue('identified')
    await w.find('[data-field="incidentBody"]').setValue('Cause found.')
    await w.find('[data-action="post"]').trigger('click')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('POST', '/api/v1/status-pages/1/incidents', { title: 'Slow API', status: 'identified', body: 'Cause found.' })
    expect(w.find('[data-incident="8"]').exists()).toBe(true)
    expect((w.find('[data-field="incidentTitle"]').element as HTMLInputElement).value).toBe('')
  })

  it('posts once when Enter is pressed again while the post is under way', async () => {
    const w = mount(IncidentsPanel, { props: { page }, ...mountOptions() })
    await flushPromises()
    let answer: (v: unknown) => void = () => {}
    vi.mocked(apiFetch).mockImplementationOnce(() => new Promise((r) => (answer = r)))
    await w.find('[data-field="incidentTitle"]').setValue('Slow API')
    // Enter in the title field submits the form; the disabled button does not stop that.
    await w.find('form').trigger('submit')
    await w.find('form').trigger('submit')
    answer({ ...incident, id: 8, title: 'Slow API' })
    await flushPromises()
    expect(vi.mocked(apiFetch).mock.calls.filter((c) => c[0] === 'POST')).toHaveLength(1)
    expect(w.findAll('[data-incident="8"]')).toHaveLength(1)
  })

  it('does not post an incident without a title', async () => {
    const w = mount(IncidentsPanel, { props: { page }, ...mountOptions() })
    await flushPromises()
    await w.find('[data-action="post"]').trigger('click')
    expect(w.text()).toContain('Enter a title of at most 200 characters.')
    expect(vi.mocked(apiFetch).mock.calls.some((c) => c[0] === 'POST')).toBe(false)
  })

  it('updates the state of an incident', async () => {
    const w = mount(IncidentsPanel, { props: { page }, ...mountOptions() })
    await flushPromises()
    await w.find('[data-incident="7"] [data-action="edit"]').trigger('click')
    await w.find('[data-field="incidentStatus"]').setValue('resolved')
    await w.find('[data-action="post"]').trigger('click')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('PUT', '/api/v1/status-incidents/7', { title: 'Database outage', status: 'resolved', body: 'Looking into it.' })
    expect(w.find('[data-incident="7"]').text()).toContain('Resolved')
  })

  it('deletes after confirmation', async () => {
    vi.mocked(confirmAction).mockResolvedValue(true)
    const w = mount(IncidentsPanel, { props: { page }, ...mountOptions() })
    await flushPromises()
    await w.find('[data-incident="7"] [data-action="delete"]').trigger('click')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('DELETE', '/api/v1/status-incidents/7')
    expect(w.find('[data-incident="7"]').exists()).toBe(false)
  })

  it('keeps the incident when the deletion is not confirmed', async () => {
    vi.mocked(confirmAction).mockResolvedValue(false)
    const w = mount(IncidentsPanel, { props: { page }, ...mountOptions() })
    await flushPromises()
    await w.find('[data-incident="7"] [data-action="delete"]').trigger('click')
    await flushPromises()
    expect(vi.mocked(apiFetch).mock.calls.some((c) => c[0] === 'DELETE')).toBe(false)
  })

  it('reports a failed post in the user language', async () => {
    const w = mount(IncidentsPanel, { props: { page }, ...mountOptions() })
    await flushPromises()
    vi.mocked(apiFetch).mockRejectedValueOnce(new ApiError(404, 'not_found', 'status page not found'))
    await w.find('[data-field="incidentTitle"]').setValue('Slow API')
    await w.find('[data-action="post"]').trigger('click')
    await flushPromises()
    expect(toasts.some((t) => t.kind === 'error' && t.message === en.errors.not_found)).toBe(true)
  })

  it('says when the incidents could not be loaded', async () => {
    vi.mocked(apiFetch).mockRejectedValue(new ApiError(500, 'internal', 'boom'))
    const w = mount(IncidentsPanel, { props: { page }, ...mountOptions() })
    await flushPromises()
    expect(w.find('.p2-hint').exists()).toBe(true)
  })
})
