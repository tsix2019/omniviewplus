// Field errors are i18n keys with parameters; views translate them.
export interface FieldError {
  key: string
  params?: Record<string, string | number>
}

export type FormErrors<K extends string> = Partial<Record<K, FieldError>>

export function required(v: string): FieldError | null {
  return v.trim() === '' ? { key: 'validation.required' } : null
}

export function maxLength(v: string, max: number): FieldError | null {
  return v.length > max ? { key: 'validation.maxLength', params: { max } } : null
}

// utf8Length counts the bytes of s in UTF-8, the way the hub limits text.
export function utf8Length(s: string): number {
  return new TextEncoder().encode(s).length
}

export function maxBytes(v: string, max: number): FieldError | null {
  return utf8Length(v) > max ? { key: 'validation.maxBytes', params: { max } } : null
}

export function intInRange(v: string, min: number, max: number): FieldError | null {
  const n = Number(v.trim())
  if (v.trim() === '' || !Number.isInteger(n) || n < min || n > max) return { key: 'validation.intRange', params: { min, max } }
  return null
}

export function numberValue(v: string): FieldError | null {
  return v.trim() === '' || !Number.isFinite(Number(v.trim())) ? { key: 'validation.number' } : null
}

export function hasErrors(e: object): boolean {
  return Object.values(e).some((v) => v !== undefined && v !== null)
}
