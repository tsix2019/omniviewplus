<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { openStream } from '@/api/sse'
import HintBox from '@/components/p2/HintBox.vue'
import { deepTabState, grantHintKey, type DeepTab, type Device, type LatestValue } from '@/models/capabilities'
import { useSnapshotStore, type SnapshotKind } from '@/stores/snapshots'
import { DEEP_TAB_COMPONENTS } from './tabs'

const props = defineProps<{ device: Device; latest: LatestValue[] }>()
const { t } = useI18n()
const snapshots = useSnapshotStore()

const SNAPSHOT_KINDS: SnapshotKind[] = ['containers', 'smart', 'pools', 'services']
// Containers and SMART are opt-in at install time (D1), so "not supported"
// there usually means the option is off; the hint names it, or the package or
// container that decides it (grantHintKey).
const UNSUPPORTED_HINT: Partial<Record<DeepTab, 'smart' | 'containers'>> = {
  containers: 'containers',
  disks: 'smart',
}

const tabs = computed(() =>
  DEEP_TAB_COMPONENTS.filter((entry) => entry.visible === undefined || entry.visible(props.latest, props.device)).map((entry) => ({
    ...entry,
    state: deepTabState(entry.key, props.device, props.latest),
  })),
)
const active = ref<DeepTab | null>(null)
const current = computed(() => tabs.value.find((tab) => tab.key === active.value) ?? tabs.value[0] ?? null)
const hintMessage = computed(() => {
  const kind = current.value?.state === 'unsupported' ? UNSUPPORTED_HINT[current.value.key] : undefined
  return kind === undefined ? undefined : t(grantHintKey(kind, props.device.install_type))
})

// Keep the selection on a listed tab when a visible() entry disappears.
watch(
  () => tabs.value.map((tab) => tab.key),
  (keys) => {
    if (active.value === null || !keys.includes(active.value)) active.value = keys[0] ?? null
  },
  { immediate: true },
)

function move(step: number): void {
  const list = tabs.value
  if (list.length === 0) return
  const index = list.findIndex((tab) => tab.key === active.value)
  const next = list[(index + step + list.length) % list.length]!
  active.value = next.key
  document.getElementById(`deep-tab-${next.key}`)?.focus()
}

// reloadLoaded fetches again the snapshots a tab has shown, after the stream
// was down or paused and snapshot events may have been missed.
function reloadLoaded(id: number): void {
  for (const kind of SNAPSHOT_KINDS) if (snapshots.get(id, kind)) void snapshots.load(id, kind)
}

let stop: () => void = () => {}
watch(
  () => props.device.id,
  (id, old) => {
    stop()
    // Snapshots of the device left behind are not kept (they can be large).
    if (old !== undefined && old !== id) snapshots.clear(old)
    // snapshot is not one of the phase 1 default events, so it is declared here.
    stop = openStream(
      [`device:${id}`],
      (event, data) => {
        if (event === 'snapshot') void snapshots.onEvent(id, data)
      },
      { events: ['snapshot'], onPoll: () => reloadLoaded(id) },
    )
  },
  { immediate: true },
)
onBeforeUnmount(() => {
  stop()
  snapshots.clear(props.device.id)
})
</script>

<template>
  <section v-if="current" class="stack" :aria-label="t('deep.title')">
    <div class="p2-tabs" role="tablist" :aria-label="t('deep.title')">
      <button
        v-for="tab in tabs"
        :id="`deep-tab-${tab.key}`"
        :key="tab.key"
        type="button"
        role="tab"
        :aria-selected="tab.key === current.key"
        :aria-controls="tab.key === current.key ? `deep-panel-${tab.key}` : undefined"
        :tabindex="tab.key === current.key ? 0 : -1"
        @click="active = tab.key"
        @keydown.right.prevent="move(1)"
        @keydown.left.prevent="move(-1)"
      >
        {{ t(`deep.tabs.${tab.key}`) }}
      </button>
    </div>
    <div :id="`deep-panel-${current.key}`" role="tabpanel" :aria-labelledby="`deep-tab-${current.key}`">
      <HintBox v-if="current.state !== 'ok'" :kind="current.state" :message="hintMessage" />
      <component :is="current.component" v-else :device="device" :latest="latest" />
    </div>
  </section>
</template>
