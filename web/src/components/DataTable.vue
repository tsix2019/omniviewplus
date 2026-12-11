<script setup lang="ts" generic="Row">
import { computed } from 'vue'
import { DASH } from '@/utils/format'
import { nextSort, sortRows, type Column, type SortState } from './table'

const props = withDefaults(
  defineProps<{
    columns: Column<Row>[]
    rows: Row[]
    rowKey: (row: Row) => string | number
    caption: string
    sort?: SortState | null
    localSort?: boolean
    emptyText?: string
  }>(),
  { sort: null, localSort: true, emptyText: '' },
)
const emit = defineEmits<{ 'update:sort': [value: SortState] }>()
defineSlots<{ [name: `cell-${string}`]: (props: { row: Row }) => unknown }>()

const shown = computed(() => (props.localSort ? sortRows(props.rows, props.columns, props.sort) : props.rows))

function ariaSort(c: Column<Row>): 'ascending' | 'descending' | 'none' | undefined {
  if (!c.sortable) return undefined
  if (props.sort?.key !== c.key) return 'none'
  return props.sort.dir === 'asc' ? 'ascending' : 'descending'
}

function cellText(row: Row, c: Column<Row>): string {
  if (c.text) return c.text(row)
  const v = (row as Record<string, unknown>)[c.key]
  return v === null || v === undefined || v === '' ? DASH : String(v)
}
</script>

<template>
  <div class="table-wrap" role="region" :aria-label="caption" tabindex="0">
    <table class="table">
      <caption class="sr-only">{{ caption }}</caption>
      <thead>
        <tr>
          <th
            v-for="c in columns"
            :key="c.key"
            scope="col"
            :class="{ 'is-end': c.align === 'end' }"
            :aria-sort="ariaSort(c)"
          >
            <button v-if="c.sortable" type="button" class="table__sort" @click="emit('update:sort', nextSort(sort, c.key))">
              {{ c.label }}
              <span class="table__arrow" aria-hidden="true">{{ sort?.key === c.key ? (sort.dir === 'asc' ? '▲' : '▼') : '↕' }}</span>
            </button>
            <template v-else>{{ c.label }}</template>
          </th>
        </tr>
      </thead>
      <tbody>
        <tr v-if="shown.length === 0">
          <td class="table__empty" :colspan="columns.length">{{ emptyText }}</td>
        </tr>
        <tr v-for="row in shown" :key="rowKey(row)">
          <td v-for="c in columns" :key="c.key" :class="{ 'is-end': c.align === 'end' }">
            <slot :name="`cell-${c.key}`" :row="row">{{ cellText(row, c) }}</slot>
          </td>
        </tr>
      </tbody>
    </table>
  </div>
</template>

<style scoped>
.table-wrap {
  overflow-x: auto;
  border-radius: var(--ovp-radius-md);
}

.table {
  width: 100%;
  border-collapse: collapse;
  font-size: var(--ovp-text-sm);
  font-variant-numeric: tabular-nums;
}

th,
td {
  padding: var(--ovp-space-2) var(--ovp-space-3);
  text-align: start;
  border-bottom: 1px solid var(--ovp-border);
  white-space: nowrap;
}

th {
  color: var(--ovp-text-2);
  font-weight: var(--ovp-weight-medium);
  font-size: var(--ovp-text-xs);
  text-transform: uppercase;
  letter-spacing: 0.04em;
}

.is-end {
  text-align: end;
}

tbody tr:hover {
  background: var(--ovp-accent-soft);
}

.table__sort {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 0;
  border: 0;
  background: none;
  color: inherit;
  font: inherit;
  text-transform: inherit;
  letter-spacing: inherit;
  cursor: pointer;
}

.table__arrow {
  font-size: 0.8em;
  opacity: 0.7;
}

.table__empty {
  padding: var(--ovp-space-5);
  text-align: center;
  color: var(--ovp-text-2);
}
</style>
