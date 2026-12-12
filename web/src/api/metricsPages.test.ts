import { describe, expect, it, vi } from 'vitest'
import { ApiError } from './client'
import { fetchAllSeries, MAX_SERIES } from './metricsPages'
import type { MetricsResponse } from './types'

const BASE = '/api/v1/metrics?metric=cpu.usage&from=1&to=2'

type Get = <T>(path: string) => Promise<T>
// mock types a page reader for fetchAllSeries and records its calls.
const mock = (fn: (path: string) => Promise<MetricsResponse>) => vi.fn(fn)
const asGet = (fn: ReturnType<typeof mock>) => fn as unknown as Get

function series(id: number) {
  return { device_id: id, metric: 'cpu.usage', label: '', points: [{ ts: 1, avg: id, max: id }] }
}

function page(ids: number[], next: string | null, from = 1, to = 2): MetricsResponse {
  return { from, to, series: ids.map(series), next_cursor: next }
}

// pager answers BASE with the first page and BASE&cursor=<c> with pages[c].
function pager(first: MetricsResponse, pages: Record<string, MetricsResponse | Error>) {
  return mock(async (path) => {
    if (path === BASE) return first
    const cursor = new URL(path, 'http://x').searchParams.get('cursor') ?? ''
    expect(path).toBe(`${BASE}&cursor=${encodeURIComponent(cursor)}`)
    const p = pages[cursor]
    if (p === undefined) throw new Error(`unexpected ${path}`)
    if (p instanceof Error) throw p
    return p
  })
}

describe('fetchAllSeries', () => {
  it('reads a single page once', async () => {
    const get = pager(page([1, 2], null), {})
    const got = await fetchAllSeries(BASE, asGet(get))
    expect(get).toHaveBeenCalledTimes(1)
    expect(got).toEqual({ resp: page([1, 2], null), truncated: false, error: null })
  })

  it('treats a response without next_cursor as the last page', async () => {
    const get = mock(async () => ({ from: 1, to: 2, series: [series(1)] }) as unknown as MetricsResponse)
    expect(await fetchAllSeries(BASE, asGet(get))).toEqual({ resp: page([1], null), truncated: false, error: null })
  })

  it('merges three pages in order, keeping the window of the first', async () => {
    const get = pager(page([1, 2], 'c1'), { c1: page([3, 4], 'c/2+='), 'c/2+=': page([5], null, 7, 8) })
    const got = await fetchAllSeries(BASE, asGet(get))
    expect(get.mock.calls.map((c) => c[0])).toEqual([BASE, `${BASE}&cursor=c1`, `${BASE}&cursor=c%2F2%2B%3D`])
    expect(got.truncated).toBe(false)
    expect(got.resp).toEqual(page([1, 2, 3, 4, 5], null))
  })

  it('stops at the series limit and says so without asking for more', async () => {
    const get = pager(page([1, 2], 'c1'), { c1: page([3, 4], 'c2'), c2: page([5, 6], null) })
    const got = await fetchAllSeries(BASE, asGet(get), 4)
    expect(get).toHaveBeenCalledTimes(2)
    expect(got.truncated).toBe(true)
    expect(got.resp.series.map((s) => s.device_id)).toEqual([1, 2, 3, 4])
    expect(got.resp.next_cursor).toBeNull()
  })

  it('cuts a page that goes past the limit', async () => {
    const get = pager(page([1, 2, 3], null), {})
    const got = await fetchAllSeries(BASE, asGet(get), 2)
    expect(got.truncated).toBe(true)
    expect(got.resp.series.map((s) => s.device_id)).toEqual([1, 2])
  })

  it('is not truncated when the last page ends exactly at the limit', async () => {
    const get = pager(page([1, 2], 'c1'), { c1: page([3, 4], null) })
    expect((await fetchAllSeries(BASE, asGet(get), 4)).truncated).toBe(false)
  })

  it('stops after the page limit when the hub keeps returning a cursor', async () => {
    const get = mock(async (path) => page([], `more${path.length}`))
    const got = await fetchAllSeries(BASE, asGet(get))
    expect(MAX_SERIES).toBe(3000)
    expect(get).toHaveBeenCalledTimes(Math.ceil(MAX_SERIES / 300) + 1)
    expect(got.truncated).toBe(true)
    expect(got.resp.series).toEqual([])
  })

  it('fails when the first page fails', async () => {
    const err = new ApiError(400, 'bad_request', 'invalid metric')
    const get = mock(async () => {
      throw err
    })
    await expect(fetchAllSeries(BASE, asGet(get))).rejects.toBe(err)
  })

  it('keeps the pages before a later page that failed, and stops there', async () => {
    const err = new ApiError(400, 'bad_request', 'invalid cursor')
    const get = pager(page([1], 'c1'), { c1: page([2], 'c2'), c2: err, c3: page([3], null) })
    const got = await fetchAllSeries(BASE, asGet(get))
    expect(get).toHaveBeenCalledTimes(3)
    expect(got).toEqual({ resp: page([1, 2], null), truncated: true, error: err })
  })
})
