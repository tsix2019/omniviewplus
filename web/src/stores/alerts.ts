import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { apiFetch } from '@/api/client'
import { withQuery } from '@/api/query'
import { openStream } from '@/api/sse'
import type { Alert, AlertList } from '@/api/types'

const FIRING_PAGE = 200
const FIRING_MAX_PAGES = 5
const HISTORY_PAGE = 50

// next_cursor is null on the last page; the store keeps "" for "no cursor".
function cursorOf(page: { next_cursor?: string | null }): string {
  return page.next_cursor ?? ''
}

export const useAlertsStore = defineStore('alerts', () => {
  const firing = ref<Alert[]>([])
  const history = ref<Alert[]>([])
  const historyCursor = ref('')
  const historyLoaded = ref(false)
  const firingCount = computed(() => firing.value.length)

  async function loadFiring(): Promise<void> {
    const items: Alert[] = []
    let cursor = ''
    for (let i = 0; i < FIRING_MAX_PAGES; i++) {
      const page = await apiFetch<AlertList>('GET', withQuery('/api/v1/alerts', { state: 'firing', limit: FIRING_PAGE, cursor: cursor || undefined }))
      items.push(...page.items)
      cursor = cursorOf(page)
      if (cursor === '') break
    }
    firing.value = items
  }

  async function loadHistory(more = false): Promise<void> {
    const cursor = more ? historyCursor.value : ''
    const page = await apiFetch<AlertList>('GET', withQuery('/api/v1/alerts', { state: 'all', limit: HISTORY_PAGE, cursor: cursor || undefined }))
    history.value = more ? [...history.value, ...page.items] : page.items
    historyCursor.value = cursorOf(page)
    historyLoaded.value = true
  }

  function replace(a: Alert): void {
    firing.value = a.resolved_at === null ? firing.value.map((x) => (x.id === a.id ? a : x)) : firing.value.filter((x) => x.id !== a.id)
    history.value = history.value.map((x) => (x.id === a.id ? a : x))
  }

  async function ack(id: number): Promise<Alert> {
    const a = await apiFetch<Alert>('POST', `/api/v1/alerts/${id}/ack`)
    replace(a)
    return a
  }

  function withEscalation(a: Alert, stored: number | undefined): Alert {
    return a.escalated_at === undefined && stored !== undefined ? { ...a, escalated_at: stored } : a
  }

  function onEvent(name: string, data: unknown): void {
    const a = data as Alert
    if (name === 'alert.fired') {
      firing.value = [a, ...firing.value.filter((x) => x.id !== a.id)]
      if (historyLoaded.value) history.value = [a, ...history.value.filter((x) => x.id !== a.id)]
    } else if (name === 'alert.resolved') {
      // The hub publishes its in-memory copy, which may lack escalated_at;
      // keep the one the panel already has.
      const known = firing.value.find((x) => x.id === a.id)?.escalated_at
      firing.value = firing.value.filter((x) => x.id !== a.id)
      history.value = history.value.map((x) => (x.id === a.id ? withEscalation(a, x.escalated_at ?? known) : x))
    }
  }

  let users = 0
  let cancel: (() => void) | null = null

  function startLive(): void {
    users++
    if (cancel) return
    cancel = openStream(['alerts'], onEvent, { onPoll: () => void loadFiring().catch(() => {}) })
  }

  function stopLive(): void {
    users = Math.max(0, users - 1)
    if (users > 0 || !cancel) return
    cancel()
    cancel = null
  }

  return { firing, history, historyCursor, historyLoaded, firingCount, loadFiring, loadHistory, ack, onEvent, startLive, stopLive }
})
