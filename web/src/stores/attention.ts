import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { countBySeverity, sortItems, type AttentionItem } from '@/models/attention'
import { apiFetch } from '@/api/client'
import type { Schemas } from '@/api/types'

// The hub caches the list for 60 s; so does the client.
export const CACHE_MS = 60_000
// The list has no live events, so it is polled while a page shows it.
export const POLL_MS = CACHE_MS

export const useAttentionStore = defineStore('p2-attention', () => {
  const items = ref<AttentionItem[]>([])
  const generatedAt = ref(0)
  const loading = ref(false)
  const failed = ref(false)
  // loaded turns true with the first list and stays true: before it, an
  // empty list means "not known yet", not "nothing needs attention".
  const loaded = ref(false)
  let fetchedAt = 0
  let pending: Promise<void> | null = null

  const counts = computed(() => countBySeverity(items.value))

  // load keeps the items it has when a request fails and sets failed, so the
  // page can say they may be out of date. A load still running is shared.
  function load(force = false): Promise<void> {
    if (!force && fetchedAt > 0 && Date.now() - fetchedAt < CACHE_MS) return Promise.resolve()
    if (pending) return pending
    loading.value = true
    pending = apiFetch<Schemas['AttentionList']>('GET', '/api/v1/attention')
      .then((list) => {
        items.value = sortItems(list.items)
        generatedAt.value = list.generated_at
        fetchedAt = Date.now()
        loaded.value = true
        failed.value = false
      })
      .catch(() => {
        failed.value = true
      })
      .finally(() => {
        loading.value = false
        pending = null
      })
    return pending
  }

  // One timer serves every component that polls (the attention page and the
  // overview badge); it runs while at least one of them is mounted. A tick is
  // skipped while the tab is hidden or a load is still running, and the list
  // is loaded again (unless the cached one is still fresh) when the tab
  // becomes visible.
  let pollers = 0
  let timer: ReturnType<typeof setInterval> | undefined

  function tick(): void {
    if (document.hidden || loading.value) return
    void load(true)
  }

  function onVisibility(): void {
    if (document.hidden || loading.value) return
    // A load that really goes out restarts the poll interval, so the next
    // tick does not fetch the same list again right away.
    const fresh = fetchedAt > 0 && Date.now() - fetchedAt < CACHE_MS
    void load()
    if (!fresh && timer !== undefined) {
      clearInterval(timer)
      timer = setInterval(tick, POLL_MS)
    }
  }

  function startPolling(): void {
    pollers++
    if (pollers > 1) return
    timer = setInterval(tick, POLL_MS)
    document.addEventListener('visibilitychange', onVisibility)
  }

  function stopPolling(): void {
    if (pollers === 0) return
    pollers--
    if (pollers > 0) return
    clearInterval(timer)
    timer = undefined
    document.removeEventListener('visibilitychange', onVisibility)
  }

  return { items, generatedAt, loading, failed, loaded, counts, load, startPolling, stopPolling }
})
