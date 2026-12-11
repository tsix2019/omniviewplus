<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { RANGES, type RangeKey } from '@/models/metrics'
import SegmentedControl from './SegmentedControl.vue'

const props = withDefaults(defineProps<{ label?: string }>(), { label: '' })
const model = defineModel<RangeKey>({ required: true })
const { t } = useI18n()

const LABEL_KEYS: Record<RangeKey, string> = {
  '1h': 'range.h1',
  '6h': 'range.h6',
  '24h': 'range.h24',
  '7d': 'range.d7',
  '30d': 'range.d30',
  '1y': 'range.y1',
}
const options = computed(() => RANGES.map((r) => ({ value: r, label: t(LABEL_KEYS[r]) })))
</script>

<template>
  <SegmentedControl v-model="model" :options="options" :label="props.label || t('range.label')" />
</template>
