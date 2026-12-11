import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { apiFetch } from '@/api/client'
import type { About, UpdateInfo, UpdateStatus } from '@/api/types'

// fromStatus converts the update-check answer (0 and "" for unknown) to the
// shape used by /system/about (null for unknown).
export function fromStatus(s: UpdateStatus): UpdateInfo {
  return {
    enabled: s.enabled,
    checked_at: s.checked_at > 0 ? s.checked_at : null,
    latest: s.latest !== '' ? s.latest : null,
    available: s.available,
    notes_url: s.notes_url !== '' ? s.notes_url : null,
  }
}

export const useAboutStore = defineStore('about', () => {
  const about = ref<About | null>(null)
  const checking = ref(false)
  const updateAvailable = computed(() => about.value?.update.available === true)

  async function load(): Promise<void> {
    about.value = await apiFetch<About>('GET', '/api/v1/system/about')
  }

  async function checkNow(): Promise<void> {
    checking.value = true
    try {
      // The hub asks GitHub before it answers, and its client may take minutes.
      const status = await apiFetch<UpdateStatus>('POST', '/api/v1/system/update-check', undefined, { timeoutMs: 5 * 60_000 })
      if (about.value) about.value = { ...about.value, update: fromStatus(status) }
    } finally {
      checking.value = false
    }
  }

  return { about, checking, updateAvailable, load, checkNow }
})
