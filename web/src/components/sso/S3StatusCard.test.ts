import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import { apiFetch } from '@/api/client'
import { mountOptions } from '@/test/mount'
import S3StatusCard from './S3StatusCard.vue'

// Unconfigured, the hub still reports keep (the config default) and may
// report the result of an earlier run.
const off = { configured: false, endpoint: '', region: '', bucket: '', prefix: '', keep: 30, last_upload_at: 0, last_object: '', last_error: '' }

describe('S3StatusCard', () => {
  // Braces: a function returned from beforeEach would run as the teardown.
  beforeEach(() => {
    vi.mocked(apiFetch).mockReset()
  })

  it('explains how to enable S3 backup', async () => {
    vi.mocked(apiFetch).mockResolvedValue(off)
    const w = mount(S3StatusCard, mountOptions())
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('GET', '/api/v1/system/s3')
    expect(w.text()).toContain('OVP_BACKUP_S3_ENDPOINT')
    expect(w.find('input').exists()).toBe(false)
    expect(w.find('dl').exists()).toBe(false)
    expect(w.text()).not.toContain('Failing')
  })

  it('shows the configuration and the last result read-only', async () => {
    vi.mocked(apiFetch).mockResolvedValue({
      configured: true, endpoint: 'https://s3.example.com', region: 'eu-1', bucket: 'ovp', prefix: 'hub/', keep: 30,
      last_upload_at: 1790000000000, last_object: 'hub/ovp-20260921-120000.db', last_error: 'AccessDenied <b>x</b>',
    })
    const w = mount(S3StatusCard, mountOptions())
    await flushPromises()
    const text = w.text()
    expect(text).toContain('https://s3.example.com')
    expect(text).toContain('eu-1')
    expect(text).toContain('ovp')
    expect(text).toContain('30')
    expect(text).toContain('hub/ovp-20260921-120000.db')
    expect(text).toContain('AccessDenied <b>x</b>')
    expect(w.find('dd b').exists()).toBe(false)
    expect(text).toContain('Failing')
    expect(text).not.toContain('Not yet run')
    expect(w.find('input').exists()).toBe(false)
  })

  it('says when nothing has been uploaded yet', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ ...off, configured: true, endpoint: 'https://minio.example.com', bucket: 'b' })
    const w = mount(S3StatusCard, mountOptions())
    await flushPromises()
    expect(w.text()).toContain('None yet')
    expect(w.text()).toContain('Not yet run')
    expect(w.find('.pill--muted').text()).toBe('Not yet run')
    expect(w.text()).not.toContain('OK')
    expect(w.text()).not.toContain('Failing')
  })

  it('says OK after a successful upload', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ ...off, configured: true, endpoint: 'https://s3.example.com', bucket: 'b', last_upload_at: 1790000000000, last_object: 'ovp-1.db' })
    const w = mount(S3StatusCard, mountOptions())
    await flushPromises()
    expect(w.find('.pill--ok').text()).toBe('OK')
  })

  it('marks a plain-http endpoint', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ ...off, configured: true, endpoint: 'http://minio:9000', bucket: 'b' })
    const w = mount(S3StatusCard, mountOptions())
    await flushPromises()
    expect(w.text()).toContain('Unencrypted HTTP')
  })

  it('shows the result of an earlier run while S3 is off', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ ...off, last_upload_at: 1790000000000, last_object: 'old/ovp-1.db', last_error: '' })
    const w = mount(S3StatusCard, mountOptions())
    await flushPromises()
    expect(w.text()).toContain('OVP_BACKUP_S3_ENDPOINT')
    expect(w.text()).toContain('old/ovp-1.db')
  })

  it('says when the status cannot be loaded', async () => {
    vi.mocked(apiFetch).mockRejectedValueOnce(new Error('down'))
    const w = mount(S3StatusCard, mountOptions())
    await flushPromises()
    expect(w.text()).toContain('Could not load the data.')
  })
})
