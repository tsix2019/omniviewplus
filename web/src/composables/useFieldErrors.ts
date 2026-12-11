import { useI18n } from 'vue-i18n'
import type { FieldError } from '@/models/validation'

// useFieldErrors returns a translator for the field errors produced by models/.
export function useFieldErrors(): (e?: FieldError | null) => string {
  const { t } = useI18n()
  return (e) => (e ? t(e.key, e.params ?? {}) : '')
}
