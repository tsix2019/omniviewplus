import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { apiFetch } from '@/api/client'
import type { About } from '@/api/types'
import { fromStatus, useAboutStore } from './about'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
const api = vi.mocked(apiFetch)

const about: About = {
  name: 'OmniViewPlus', version: '0.1.0', commit: 'abc1234', built: '2027-01-15',
  repo_url: 'https://github.com/tsix2019/omniviewplus', issues_url: 'https://github.com/tsix2019/omniviewplus/issues',
  site_url: 'https://tsix2019.github.io/omniviewplus/', contact_email: 'tsix2019@gmail.com', license: 'Apache-2.0',
  install_type: 'binary', update: { enabled: true, checked_at: null, latest: null, available: false, notes_url: null },
}

beforeEach(() => {
  setActivePinia(createPinia())
  api.mockReset()
})

describe('about store', () => {
  it('loads about and merges the result of a manual check', async () => {
    const store = useAboutStore()
    api.mockResolvedValueOnce(about)
    await store.load()
    expect(store.updateAvailable).toBe(false)
    api.mockResolvedValueOnce({ enabled: true, checked_at: 5, latest: '0.2.0', available: true, notes_url: 'https://x/notes' })
    await store.checkNow()
    // The hub's GitHub client may take minutes.
    expect(api).toHaveBeenLastCalledWith('POST', '/api/v1/system/update-check', undefined, { timeoutMs: 300_000 })
    expect(store.about?.update).toEqual({ enabled: true, checked_at: 5, latest: '0.2.0', available: true, notes_url: 'https://x/notes' })
    expect(store.updateAvailable).toBe(true)
    expect(store.checking).toBe(false)
  })

  it('normalises empty update fields to null', () => {
    expect(fromStatus({ enabled: true, checked_at: 0, latest: '', available: false, notes_url: '' })).toEqual({
      enabled: true, checked_at: null, latest: null, available: false, notes_url: null,
    })
  })
})
