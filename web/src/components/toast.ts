import { reactive } from 'vue'

export type ToastKind = 'success' | 'error' | 'info'

export interface Toast {
  id: number
  kind: ToastKind
  message: string
}

export const toasts = reactive<Toast[]>([])

let seq = 0

export function dismissToast(id: number): void {
  const i = toasts.findIndex((t) => t.id === id)
  if (i >= 0) toasts.splice(i, 1)
}

// pushToast shows a short message; errors stay longer. timeout 0 keeps it
// until dismissed.
export function pushToast(t: { kind: ToastKind; message: string; timeout?: number }): number {
  const id = ++seq
  toasts.push({ id, kind: t.kind, message: t.message })
  const ms = t.timeout ?? (t.kind === 'error' ? 8000 : 4000)
  if (ms > 0) setTimeout(() => dismissToast(id), ms)
  return id
}
