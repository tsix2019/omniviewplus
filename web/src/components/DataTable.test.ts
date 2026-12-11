import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { h, type Component } from 'vue'
import { mountOptions } from '@/test/mount'
import DataTable from './DataTable.vue'
import { nextSort, sortRows, type Column } from './table'

// Generic components cannot be instantiated with a type argument in mount();
// use the erased component type in this test.
const Table = DataTable as unknown as Component

interface Row {
  id: number
  name: string
  cpu: number | null
}

const rows: Row[] = [
  { id: 1, name: 'node10', cpu: 5 },
  { id: 2, name: 'node9', cpu: null },
  { id: 3, name: 'alpha', cpu: 50 },
]
const columns: Column<Row>[] = [
  { key: 'name', label: 'Name', sortable: true },
  { key: 'cpu', label: 'CPU', sortable: true, align: 'end' },
  { key: 'id', label: 'Id' },
]

describe('sorting helpers', () => {
  it('cycles direction and sorts nulls last', () => {
    expect(nextSort(null, 'name')).toEqual({ key: 'name', dir: 'asc' })
    expect(nextSort({ key: 'name', dir: 'asc' }, 'name')).toEqual({ key: 'name', dir: 'desc' })
    expect(nextSort({ key: 'name', dir: 'desc' }, 'cpu')).toEqual({ key: 'cpu', dir: 'asc' })
    expect(sortRows(rows, columns, { key: 'name', dir: 'asc' }).map((r) => r.name)).toEqual(['alpha', 'node9', 'node10'])
    expect(sortRows(rows, columns, { key: 'cpu', dir: 'desc' }).map((r) => r.id)).toEqual([3, 1, 2])
    expect(sortRows(rows, columns, { key: 'cpu', dir: 'asc' }).map((r) => r.id)).toEqual([1, 3, 2])
  })
})

describe('DataTable', () => {
  function render(props: Record<string, unknown> = {}) {
    return mount(Table, {
      ...mountOptions(),
      props: { columns, rows, rowKey: (r: Row) => r.id, caption: 'Devices', ...props },
      slots: { 'cell-name': (p: { row: Row }) => h('strong', p.row.name.toUpperCase()) },
    })
  }

  it('marks sortable headers with aria-sort', () => {
    const w = render({ sort: { key: 'cpu', dir: 'desc' } })
    const ths = w.findAll('th')
    expect(ths[0]!.attributes('aria-sort')).toBe('none')
    expect(ths[1]!.attributes('aria-sort')).toBe('descending')
    expect(ths[2]!.attributes('aria-sort')).toBeUndefined()
    expect(w.find('caption').text()).toBe('Devices')
  })

  it('emits the next sort when a header is activated', async () => {
    const w = render({ sort: { key: 'name', dir: 'asc' } })
    await w.findAll('th button')[0]!.trigger('click')
    expect(w.emitted('update:sort')).toEqual([[{ key: 'name', dir: 'desc' }]])
  })

  it('sorts locally, renders slots and the dash for missing values', () => {
    const w = render({ sort: { key: 'cpu', dir: 'desc' } })
    const firstCells = w.findAll('tbody tr').map((tr) => tr.find('td').text())
    expect(firstCells).toEqual(['ALPHA', 'NODE10', 'NODE9'])
    expect(w.findAll('tbody tr')[2]!.findAll('td')[1]!.text()).toBe('—')
  })

  it('keeps the given order when local sorting is off and shows the empty text', () => {
    expect(render({ sort: { key: 'name', dir: 'asc' }, localSort: false }).findAll('tbody tr')[0]!.text()).toContain('NODE10')
    expect(render({ rows: [], emptyText: 'Nothing here' }).find('tbody').text()).toBe('Nothing here')
  })
})
