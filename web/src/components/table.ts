export interface Column<R> {
  key: string
  label: string
  sortable?: boolean
  align?: 'start' | 'end'
  // sortValue overrides row[key] for sorting.
  sortValue?: (row: R) => string | number | null
  // text overrides row[key] for the default cell content.
  text?: (row: R) => string
}

export interface SortState {
  key: string
  dir: 'asc' | 'desc'
}

export function nextSort(current: SortState | null, key: string): SortState {
  if (current && current.key === key) return { key, dir: current.dir === 'asc' ? 'desc' : 'asc' }
  return { key, dir: 'asc' }
}

const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' })

function valueOf<R>(row: R, column: Column<R> | undefined, key: string): string | number | null {
  if (column?.sortValue) return column.sortValue(row)
  const v = (row as Record<string, unknown>)[key]
  if (typeof v === 'number' || typeof v === 'string') return v
  if (typeof v === 'boolean') return v ? 1 : 0
  return null
}

// sortRows sorts a copy; missing values always go last.
export function sortRows<R>(rows: readonly R[], columns: Column<R>[], sort: SortState | null): R[] {
  if (!sort) return [...rows]
  const column = columns.find((c) => c.key === sort.key)
  const sign = sort.dir === 'asc' ? 1 : -1
  return rows
    .map((row, index) => ({ row, index, v: valueOf(row, column, sort.key) }))
    .sort((a, b) => {
      if (a.v === null && b.v === null) return a.index - b.index
      if (a.v === null) return 1
      if (b.v === null) return -1
      const c = typeof a.v === 'number' && typeof b.v === 'number' ? a.v - b.v : collator.compare(String(a.v), String(b.v))
      return c !== 0 ? sign * c : a.index - b.index
    })
    .map((x) => x.row)
}
