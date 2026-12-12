<script setup lang="ts">
// grid-layout-plus injects its own stylesheet from its JS module (a <style>
// element, allowed by the CSP's style-src 'unsafe-inline'), so there is no
// separate CSS file to import.
import { GridItem, GridLayout } from 'grid-layout-plus'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { onBeforeRouteLeave, onBeforeRouteUpdate, useRoute, useRouter } from 'vue-router'
import WidgetFrame from '@/components/dashboards/WidgetFrame.vue'
import WidgetOptionsForm from '@/components/dashboards/WidgetOptionsForm.vue'
import { WIDGET_COMPONENTS } from '@/components/dashboards/widgets'
import HintBox from '@/components/p2/HintBox.vue'
import {
  addWidget,
  applyGrid,
  canAddWidget,
  emptyLayout,
  removeWidget,
  replaceWidget,
  stackedOrder,
  toGrid,
  validateLayout,
  validName,
  WIDGET_TYPES,
  type Dashboard,
  type DashboardLayout,
  type DashboardWidget,
  type GridItem as GridCell,
  type LayoutIssue,
  type WidgetType,
} from '@/models/dashboards'
import { ApiError } from '@/api/client'
import { pushToast } from '@/components/toast'
import { useDashboardsStore } from '@/stores/dashboards'
import { confirmAction } from '@/composables/useConfirm'
import { errorText } from '@/composables/useErrorText'

const ROW_HEIGHT = 60
const MARGIN = 10 // grid-layout-plus default margin
// WidgetFrame: a 40 px header (32 + 8 margin) and 12 px of padding above and below.
const FRAME_PADDING = 24
const FRAME_CHROME = 40 + FRAME_PADDING
// A chart draws at least 120 px, which needs three rows.
const MIN_ROWS: Partial<Record<WidgetType, number>> = { chart: 3 }

const props = withDefaults(defineProps<{ id: number; startEditing?: boolean }>(), { startEditing: false })
const { t } = useI18n()
const store = useDashboardsStore()
const route = useRoute()
const router = useRouter()

const dashboard = ref<Dashboard | null>(null)
const state = ref<'loading' | 'ready' | 'missing' | 'error'>('loading')
const editing = ref(false)
const dirty = ref(false)
const draftName = ref('')
const draftShared = ref(false)
const draftLayout = ref<DashboardLayout>(emptyLayout())
const grid = ref<GridCell[]>([])
const errors = ref<LayoutIssue[]>([])
const saving = ref(false)
const addType = ref<WidgetType>('chart')
const optionsOpen = ref(false)
const optionsWidget = ref<DashboardWidget | null>(null)
const narrow = ref(false)

// Edit controls exist only when the hub says this caller may change the
// dashboard: never for someone else's shared dashboard or a read-only token.
const canEdit = computed(() => dashboard.value?.can_edit === true)
const layout = computed(() => (editing.value ? draftLayout.value : (dashboard.value?.layout ?? emptyLayout())))
const byId = computed(() => new Map(layout.value.widgets.map((w) => [w.id, w])))
const cells = computed(() =>
  grid.value.flatMap((g) => {
    const w = byId.value.get(String(g.i))
    return w ? [{ g, w }] : []
  }),
)
const stacked = computed(() => stackedOrder(layout.value.widgets))
const full = computed(() => !canAddWidget(draftLayout.value))

function cellHeight(h: number): number {
  return h * ROW_HEIGHT + (h - 1) * MARGIN
}

// contentHeight leaves room for the frame header only when WidgetFrame shows
// one: with a title, or while editing.
function contentHeight(h: number, title: string): number {
  return cellHeight(h) - (title !== '' || editing.value ? FRAME_CHROME : FRAME_PADDING)
}

function clone<T>(v: T): T {
  return JSON.parse(JSON.stringify(v)) as T
}

function startEdit(): void {
  const d = dashboard.value
  if (!d || !d.can_edit) return
  draftName.value = d.name
  draftShared.value = d.shared
  draftLayout.value = clone(d.layout)
  grid.value = toGrid(draftLayout.value)
  errors.value = []
  dirty.value = false
  editing.value = true
}

function stopEdit(): void {
  editing.value = false
  dirty.value = false
  errors.value = []
  optionsOpen.value = false
  grid.value = toGrid(dashboard.value?.layout ?? emptyLayout())
}

// leaveEditAddress drops ?edit=1 (set when a new dashboard opens in edit
// mode), so a reload after Save or Cancel shows the dashboard, not the editor.
function leaveEditAddress(): void {
  if (route.query.edit === undefined) return
  const query = { ...route.query }
  delete query.edit
  void router.replace({ query })
}

function cancel(): void {
  stopEdit()
  leaveEditAddress()
}

let loadSeq = 0
async function load(): Promise<void> {
  const mine = ++loadSeq
  editing.value = false
  dirty.value = false
  errors.value = []
  state.value = 'loading'
  try {
    const d = await store.fetchOne(props.id)
    if (mine !== loadSeq) return
    dashboard.value = d
    grid.value = toGrid(d.layout)
    state.value = 'ready'
    if (props.startEditing && d.can_edit && !narrow.value) startEdit()
  } catch (err) {
    if (mine !== loadSeq) return
    dashboard.value = null
    // Another user's private dashboard answers 404, like a missing one.
    state.value = err instanceof ApiError && (err.status === 404 || err.status === 403) ? 'missing' : 'error'
  }
}

// syncGrid copies the dragged positions back into the draft.
function syncGrid(): void {
  draftLayout.value = applyGrid(draftLayout.value, grid.value)
}

function configure(id: string): void {
  syncGrid()
  optionsWidget.value = draftLayout.value.widgets.find((w) => w.id === id) ?? null
  optionsOpen.value = optionsWidget.value !== null
}

function add(): void {
  syncGrid()
  if (!canAddWidget(draftLayout.value)) {
    errors.value = [{ key: 'dashboards.errors.tooMany' }]
    return
  }
  const result = addWidget(draftLayout.value, addType.value)
  draftLayout.value = result.layout
  grid.value = toGrid(result.layout)
  dirty.value = true
  configure(result.id)
}

function onOptionsSaved(widget: DashboardWidget): void {
  syncGrid()
  draftLayout.value = replaceWidget(draftLayout.value, widget)
  dirty.value = true
}

async function removeOne(id: string): Promise<void> {
  if (!(await confirmAction({ title: t('p2common.confirmTitle'), message: t('dashboards.editor.confirmRemove'), danger: true }))) return
  syncGrid()
  draftLayout.value = removeWidget(draftLayout.value, id)
  grid.value = toGrid(draftLayout.value)
  dirty.value = true
}

// issueText names the widget at fault by its title, or else by its type and
// place in the grid (rows and columns counted from 1).
function issueText(issue: LayoutIssue): string {
  const message = t(issue.key)
  const w = issue.widget === undefined ? undefined : draftLayout.value.widgets[issue.widget]
  if (!w) return message
  const widget = w.title.trim() || t('dashboards.errors.widgetAt', { type: t(`dashboards.types.${w.type}`), row: w.y + 1, col: w.x + 1 })
  return t('dashboards.errors.inWidget', { widget, message })
}

function markDirty(): void {
  if (editing.value) dirty.value = true
}

async function save(): Promise<void> {
  syncGrid()
  errors.value = [...(validName(draftName.value) ? [] : [{ key: 'dashboards.errors.name' }]), ...validateLayout(draftLayout.value)]
  if (errors.value.length > 0) return
  saving.value = true
  try {
    const saved = await store.save(props.id, { name: draftName.value.trim(), shared: draftShared.value, layout: draftLayout.value })
    dashboard.value = saved
    pushToast({ kind: 'success', message: t('dashboards.editor.saved') })
    stopEdit()
    leaveEditAddress()
  } catch (err) {
    pushToast({ kind: 'error', message: errorText(err) })
  } finally {
    saving.value = false
  }
}

function beforeUnload(e: BeforeUnloadEvent): void {
  if (!(editing.value && dirty.value)) return
  e.preventDefault()
  // Older browsers show the prompt only when returnValue is set.
  e.returnValue = ''
}

// An async guard: the navigation waits for the answer of the confirm dialog.
// Going to another dashboard reuses this view, so it is guarded the same way.
async function confirmLeave(): Promise<boolean> {
  return !(editing.value && dirty.value) || (await confirmAction({ title: t('p2common.confirmTitle'), message: t('dashboards.editor.unsaved') }))
}
onBeforeRouteLeave(confirmLeave)
onBeforeRouteUpdate(confirmLeave)

let media: MediaQueryList | null = null
function onMedia(e: MediaQueryListEvent): void {
  narrow.value = e.matches
  if (e.matches && editing.value && !dirty.value) stopEdit()
}

watch(
  () => props.id,
  () => void load(),
)

onMounted(() => {
  if (typeof matchMedia === 'function') {
    media = matchMedia('(max-width: 719px)')
    narrow.value = media.matches
    media.addEventListener('change', onMedia)
  }
  window.addEventListener('beforeunload', beforeUnload)
  void load()
})
onBeforeUnmount(() => {
  media?.removeEventListener('change', onMedia)
  window.removeEventListener('beforeunload', beforeUnload)
})
</script>

<template>
  <div class="page">
    <header class="page__head">
      <div class="row">
        <RouterLink to="/dashboards">{{ t('dashboards.back') }}</RouterLink>
        <input v-if="editing" v-model="draftName" class="input" maxlength="80" data-field="name" :aria-label="t('dashboards.name')" @input="dirty = true" />
        <h1 v-else>{{ dashboard?.name ?? '' }}</h1>
      </div>
      <div v-if="dashboard" class="row">
        <template v-if="editing">
          <label class="check">
            <input v-model="draftShared" type="checkbox" data-field="shared" @change="dirty = true" />
            {{ t('dashboards.shared') }}
          </label>
          <select v-model="addType" class="select" data-field="addType" :aria-label="t('dashboards.editor.addWidget')" :disabled="full">
            <option v-for="type in WIDGET_TYPES" :key="type" :value="type">{{ t(`dashboards.types.${type}`) }}</option>
          </select>
          <button type="button" class="btn" data-action="add" :disabled="full" @click="add">{{ t('dashboards.editor.add') }}</button>
          <span v-if="full" class="muted">{{ t('dashboards.editor.full') }}</span>
          <button type="button" class="btn" data-action="cancel" @click="cancel">{{ t('p2common.actions.cancel') }}</button>
          <button type="button" class="btn btn--primary" data-action="save" :disabled="saving" @click="save">{{ t('p2common.actions.save') }}</button>
        </template>
        <template v-else-if="canEdit">
          <button v-if="!narrow" type="button" class="btn" data-action="edit" @click="startEdit">{{ t('dashboards.editor.edit') }}</button>
          <span v-else class="muted">{{ t('dashboards.editor.narrow') }}</span>
        </template>
        <span v-else class="muted">{{ t('dashboards.editor.readOnly') }}</span>
      </div>
    </header>

    <ul v-if="errors.length > 0" class="p2-error" role="alert">
      <li v-for="(issue, n) in errors" :key="n">{{ issueText(issue) }}</li>
    </ul>

    <p v-if="state === 'loading'" class="muted">{{ t('p2common.state.loading') }}</p>
    <HintBox v-else-if="state === 'missing'" kind="no_data" :message="t('dashboards.notFound')" />
    <HintBox v-else-if="state === 'error'" kind="error" />
    <template v-else>
      <p v-if="layout.widgets.length === 0" class="p2-hint">{{ t('dashboards.editor.emptyLayout') }}</p>
      <div v-else-if="narrow && !editing" class="dash-stack">
        <div v-for="w in stacked" :key="w.id" :style="{ height: `${cellHeight(w.h)}px` }">
          <WidgetFrame :title="w.title" :type-label="t(`dashboards.types.${w.type}`)" :editing="false">
            <component :is="WIDGET_COMPONENTS[w.type]" :options="w.options" :title="w.title" :height="contentHeight(w.h, w.title)" />
          </WidgetFrame>
        </div>
      </div>
      <GridLayout
        v-else
        v-model:layout="grid"
        class="dash-grid"
        :col-num="layout.cols"
        :row-height="ROW_HEIGHT"
        :is-draggable="editing"
        :is-resizable="editing"
        vertical-compact
        use-css-transforms
      >
        <GridItem
          v-for="c in cells"
          :key="c.g.i"
          :i="c.g.i"
          :x="c.g.x"
          :y="c.g.y"
          :w="c.g.w"
          :h="c.g.h"
          :min-h="MIN_ROWS[c.w.type] ?? 1"
          @moved="markDirty"
          @resized="markDirty"
        >
          <WidgetFrame
            :title="c.w.title"
            :type-label="t(`dashboards.types.${c.w.type}`)"
            :editing="editing"
            @configure="configure(c.w.id)"
            @remove="removeOne(c.w.id)"
          >
            <component :is="WIDGET_COMPONENTS[c.w.type]" :options="c.w.options" :title="c.w.title" :height="contentHeight(c.g.h, c.w.title)" />
          </WidgetFrame>
        </GridItem>
      </GridLayout>
    </template>

    <WidgetOptionsForm v-model:open="optionsOpen" :widget="optionsWidget" :cols="draftLayout.cols" @save="onOptionsSaved" />
  </div>
</template>

<style scoped>
.dash-stack { display: flex; flex-direction: column; gap: var(--ovp-space-3); }
/* The library's defaults are a red drop placeholder and a dark resize corner. */
.dash-grid {
  --vgl-placeholder-bg: var(--ovp-accent);
  --vgl-resizer-border-color: var(--ovp-text-2);
}
</style>
