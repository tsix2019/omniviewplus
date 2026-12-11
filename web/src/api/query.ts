export type QueryValue = string | number | boolean | null | undefined | Array<string | number>

// withQuery appends params to path. Arrays become repeated keys, null and
// undefined are skipped, and an empty string is kept as "key=" (the API reads
// "label=" as "the unlabelled series").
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
  return s === '' ? path : `${path}?${s}`
}
