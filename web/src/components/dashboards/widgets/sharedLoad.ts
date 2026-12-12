import { apiFetch } from '@/api/client'

// The widgets of a dashboard often ask for the same thing at the same time
// (two charts of one metric, two alert lists, every status list's probes).
// shareLoad runs one task per key: callers that come while it runs, or up to
// SHARE_MS after it finished, get the same promise. Failures are not kept,
// and an answer is dropped SHARE_MS after it arrived: history URLs carry
// their time window, so a polled dashboard makes new keys all day.
export const SHARE_MS = 5_000

interface Entry {
  promise: Promise<unknown>
  settledAt: number | null
}

const entries = new Map<string, Entry>()

export function shareLoad<T>(key: string, run: () => Promise<T>): Promise<T> {
  const found = entries.get(key)
  if (found && (found.settledAt === null || Date.now() - found.settledAt < SHARE_MS)) return found.promise as Promise<T>
  const entry: Entry = { promise: Promise.resolve(), settledAt: null }
  entry.promise = run().then(
    (value) => {
      entry.settledAt = Date.now()
      setTimeout(() => {
        if (entries.get(key) === entry) entries.delete(key)
      }, SHARE_MS)
      return value
    },
    (err: unknown) => {
      if (entries.get(key) === entry) entries.delete(key)
      throw err
    },
  )
  entries.set(key, entry)
  return entry.promise as Promise<T>
}

export function sharedGet<T>(path: string): Promise<T> {
  return shareLoad(path, () => apiFetch<T>('GET', path))
}

// sharedNow is the current time rounded down to SHARE_MS, for the from/to of
// history queries: widgets that ask within the same few seconds then build
// the same URL and share the request.
export function sharedNow(): number {
  return Math.floor(Date.now() / SHARE_MS) * SHARE_MS
}

// sharedLoadSize is the number of kept entries (tests).
export function sharedLoadSize(): number {
  return entries.size
}

// forgetSharedLoads drops every kept answer (tests).
export function forgetSharedLoads(): void {
  entries.clear()
}
