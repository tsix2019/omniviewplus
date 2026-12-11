import { ApiError } from '@/api/client'
import { pushToast } from '@/components/toast'
import { hasMessage, translate } from '@/i18n'

// isTooManySeries tells the hub's "too many series" refusal of a metrics query
// apart from other bad requests.
export function isTooManySeries(err: unknown): boolean {
  return err instanceof ApiError && err.status === 400 && err.code === 'bad_request' && err.message.toLowerCase().includes('too many series')
}

// errorText turns any thrown value into a sentence for the user.
export function errorText(err: unknown): string {
  if (isTooManySeries(err)) return translate('errors.too_many_series')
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
