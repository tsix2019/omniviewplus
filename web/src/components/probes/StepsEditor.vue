<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import KeyValueRows from '@/components/p2/KeyValueRows.vue'
import { emptyStep, MAX_STEPS, PROBE_MASK, stepNeedsWrite, writesBody, type StepForm } from '@/models/probeWizard'

const model = defineModel<StepForm[]>({ required: true })
const { t } = useI18n()

const METHODS = ['GET', 'POST', 'PUT', 'DELETE', 'HEAD'] as const
// The double braces of a variable reference are passed as parameters: they
// cannot be written in the message (vue-i18n syntax) nor inside a template
// interpolation (they would end it).
const BRACES = ['{{', '}}'] as const

const needsWrite = computed(() => model.value.some(stepNeedsWrite))
const hasMask = computed(() =>
  model.value.some((s) => s.headers.some((h) => h.v.includes(PROBE_MASK)) || (writesBody(s.method) && s.body.includes(PROBE_MASK))),
)

function patch(index: number, part: Partial<StepForm>): void {
  model.value = model.value.map((step, i) => (i === index ? { ...step, ...part } : step))
}
function remove(index: number): void {
  model.value = model.value.filter((_, i) => i !== index)
}
function add(): void {
  if (model.value.length < MAX_STEPS) model.value = [...model.value, emptyStep()]
}
function move(index: number, delta: number): void {
  const to = index + delta
  if (to < 0 || to >= model.value.length) return
  const next = [...model.value]
  ;[next[index], next[to]] = [next[to], next[index]]
  model.value = next
}
function text(event: Event): string {
  return (event.target as HTMLInputElement).value
}
function num(event: Event): number {
  return Number((event.target as HTMLInputElement).value) || 0
}
</script>

<template>
  <div class="stack">
    <p v-if="hasMask" class="notice notice--info" role="status">{{ t('probeHub.steps.maskHint', { mask: PROBE_MASK }) }}</p>
    <fieldset v-for="(step, i) in model" :key="i" class="p2-tile" :data-step="i">
      <legend>{{ t('probeHub.steps.step', { n: i + 1 }) }}</legend>
      <div class="p2-form">
        <label class="p2-field">
          <span>{{ t('probeHub.steps.method') }}</span>
          <select class="select" :value="step.method" @change="patch(i, { method: text($event) as StepForm['method'] })">
            <option v-for="m in METHODS" :key="m" :value="m">{{ m }}</option>
          </select>
        </label>
        <label class="p2-field">
          <span>{{ t('probeHub.steps.url') }}</span>
          <input class="input mono" data-step-field="url" :value="step.url" placeholder="https://" @input="patch(i, { url: text($event) })" />
        </label>
        <label class="p2-field">
          <span>{{ t('probeHub.field.expectStatus') }}</span>
          <input class="input" type="number" min="0" max="599" :value="step.expectStatus" @input="patch(i, { expectStatus: num($event) })" />
        </label>
        <label class="p2-field">
          <span>{{ t('probeHub.field.expect') }}</span>
          <input class="input" :value="step.expect" @input="patch(i, { expect: text($event) })" />
        </label>
        <label class="p2-field">
          <span>{{ t('probeHub.field.jsonPath') }}</span>
          <input class="input" :value="step.jsonPath" @input="patch(i, { jsonPath: text($event) })" />
        </label>
        <label class="p2-field">
          <span>{{ t('probeHub.field.jsonExpect') }}</span>
          <input class="input" :value="step.jsonExpect" @input="patch(i, { jsonExpect: text($event) })" />
        </label>
        <div class="p2-field p2-field--wide">
          <span>{{ t('probeHub.steps.headers') }}</span>
          <KeyValueRows
            :model-value="step.headers"
            :key-label="t('probeHub.steps.headerName')"
            :value-label="t('probeHub.steps.headerValue')"
            :add-label="t('probeHub.steps.addHeader')"
            @update:model-value="patch(i, { headers: $event })"
          />
        </div>
        <label v-if="writesBody(step.method)" class="p2-field p2-field--wide">
          <span>{{ t('probeHub.steps.body') }}</span>
          <textarea class="textarea mono" :value="step.body" @input="patch(i, { body: text($event) })" />
        </label>
        <div class="p2-field p2-field--wide">
          <span>{{ t('probeHub.steps.extract') }}</span>
          <KeyValueRows
            :model-value="step.extract"
            :key-label="t('probeHub.steps.varName')"
            :value-label="t('probeHub.steps.varPath')"
            :add-label="t('probeHub.steps.addExtract')"
            @update:model-value="patch(i, { extract: $event })"
          />
        </div>
      </div>
      <div class="row">
        <button type="button" class="btn btn--ghost" :disabled="i === 0" @click="move(i, -1)">{{ t('p2common.actions.moveUp') }}</button>
        <button type="button" class="btn btn--ghost" :disabled="i === model.length - 1" @click="move(i, 1)">{{ t('p2common.actions.moveDown') }}</button>
        <button type="button" class="btn btn--danger" :disabled="model.length === 1" @click="remove(i)">{{ t('p2common.actions.remove') }}</button>
      </div>
    </fieldset>
    <div class="row">
      <button type="button" class="btn" data-action="add-step" :disabled="model.length >= MAX_STEPS" @click="add">{{ t('probeHub.steps.add') }}</button>
      <span class="muted">{{ t('probeHub.steps.max') }}</span>
    </div>
    <p class="muted">{{ t('probeHub.steps.varsHint', { open: BRACES[0], close: BRACES[1] }) }}</p>
    <p v-if="needsWrite" class="notice notice--warn" role="status">{{ t('probeHub.steps.writeHint') }}</p>
  </div>
</template>
