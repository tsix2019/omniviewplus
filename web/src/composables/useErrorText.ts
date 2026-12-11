import { ApiError } from '@/api/client'
import { pushToast } from '@/components/toast'
import { hasMessage, translate } from '@/i18n'

// errorText turns any thrown value into a sentence for the user.
export function errorText(err: unknown): string {
  if (err instanceof ApiError) {
    const key = `errors.${err.code}`
    if (hasMessage(key)) {
      const seconds = err.retryAfter ?? 0
      return translate(key, { seconds, minutes: Math.max(1, Math.ceil(seconds / 60)) })
    }
    if (err.message) return err.message
  }
  return translate('errors.unknown')
}

export function notifyError(err: unknown): void {
  pushToast({ kind: 'error', message: errorText(err) })
}
