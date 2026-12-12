import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { countBySeverity, sortItems, type AttentionItem } from '@/models/attention'
import { apiFetch } from '@/api/client'
import type { Schemas } from '@/api/types'

// The hub caches the list for 60 s; so does the client.
export const CACHE_MS = 60_000

export const useAttentionStore = defineStore('p2-attention', () => {
  const items = ref<AttentionItem[]>([])
  const generatedAt = ref(0)
  const loading = ref(false)
  const failed = ref(false)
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

  return { items, generatedAt, loading, failed, counts, load }
})
