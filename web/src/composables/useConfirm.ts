import { reactive } from 'vue'

export interface ConfirmRequest {
  title: string
  message: string
  confirmLabel?: string
  danger?: boolean
}

interface Pending extends ConfirmRequest {
  resolve: (ok: boolean) => void
}

export const confirmState = reactive<{ current: Pending | null }>({ current: null })

// confirmAction asks the user through ConfirmHost. A new request cancels the
// previous one (it resolves to false).
export function confirmAction(req: ConfirmRequest): Promise<boolean> {
  confirmState.current?.resolve(false)
  return new Promise<boolean>((resolve) => {
    confirmState.current = { ...req, resolve }
  })
}

export function settleConfirm(ok: boolean): void {
  const pending = confirmState.current
  confirmState.current = null
  pending?.resolve(ok)
}
