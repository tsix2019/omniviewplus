import { reactive } from 'vue'

export type ToastKind = 'success' | 'error' | 'info'

export interface Toast {
  id: number
  kind: ToastKind
  message: string
}

export const toasts = reactive<Toast[]>([])

let seq = 0

const MAX_TOASTS = 5
const timers = new Map<number, ReturnType<typeof setTimeout>>()

export function dismissToast(id: number): void {
  const timer = timers.get(id)
  if (timer !== undefined) clearTimeout(timer)
  timers.delete(id)
  const i = toasts.findIndex((t) => t.id === id)
  if (i >= 0) toasts.splice(i, 1)
}

// pushToast shows a short message; errors stay longer. timeout 0 keeps it
// until dismissed.
export function pushToast(t: { kind: ToastKind; message: string; timeout?: number }): number {
  const id = ++seq
  toasts.push({ id, kind: t.kind, message: t.message })
  while (toasts.length > MAX_TOASTS) dismissToast(toasts[0]!.id)
  const ms = t.timeout ?? (t.kind === 'error' ? 8000 : 4000)
  if (ms > 0) timers.set(id, setTimeout(() => dismissToast(id), ms))
  return id
}
