export type QueryValue = string | number | boolean | null | undefined | Array<string | number>

// withQuery appends params to path. Arrays become repeated keys, null and
// undefined are skipped, and an empty string is kept as "key=" (the API reads
// "label=" as "the unlabelled series"). A path that already has a query keeps
// it and gets the new params after an "&".
export function withQuery(path: string, params: Record<string, QueryValue>): string {
  const sp = new URLSearchParams()
  for (const [key, value] of Object.entries(params)) {
    if (value === undefined || value === null) continue
    if (Array.isArray(value)) {
      for (const item of value) sp.append(key, String(item))
    } else {
      sp.append(key, String(value))
    }
  }
  const s = sp.toString()
  if (s === '') return path
  if (!path.includes('?')) return `${path}?${s}`
  return path.endsWith('?') || path.endsWith('&') ? `${path}${s}` : `${path}&${s}`
}
