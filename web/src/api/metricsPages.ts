import { withQuery } from './query'
import type { MetricsResponse } from './types'

// MAX_SERIES is the most series the board and a dashboard chart read: ten
// pages of the hub's 300.
export const MAX_SERIES = 3000
// PAGE_SERIES is the hub's page size on /api/v1/metrics.
export const PAGE_SERIES = 300

export interface PagedMetrics {
  resp: MetricsResponse // all pages merged; from/to of the first page
  truncated: boolean // stopped at MAX_SERIES with a next_cursor left, or at a failed page
  error: unknown // why a page after the first failed; resp holds the pages before it. null when none failed
}

// fetchAllSeries follows next_cursor until it is null or maxSeries series
// were read. get is apiFetch or the dashboards' sharedGet; each page has its
// own URL (the cursor is part of it), so a shared cache never mixes pages of
// different queries. It reads at most ceil(maxSeries / 300) + 1 pages, so a
// hub that keeps sending a cursor cannot keep it busy forever. A failed first
// page fails the read; a later failed page ends it with the pages read so far
// and the error.
export async function fetchAllSeries(
  path: string,
  get: <T>(path: string) => Promise<T>,
  maxSeries = MAX_SERIES,
): Promise<PagedMetrics> {
  const maxPages = Math.ceil(maxSeries / PAGE_SERIES) + 1
  const first = await get<MetricsResponse>(path)
  const series = [...first.series]
  let cursor = first.next_cursor ?? null
  let error: unknown = null
  for (let pages = 1; cursor !== null && series.length < maxSeries && pages < maxPages; pages++) {
    let page: MetricsResponse
    try {
      page = await get<MetricsResponse>(withQuery(path, { cursor }))
    } catch (e) {
      error = e
      break
    }
    series.push(...page.series)
    cursor = page.next_cursor ?? null
  }
  return {
    resp: { from: first.from, to: first.to, series: series.slice(0, maxSeries), next_cursor: null },
    truncated: cursor !== null || series.length > maxSeries,
    error,
  }
}
