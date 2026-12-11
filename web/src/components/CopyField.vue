<script setup lang="ts">
import { onBeforeUnmount, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import FormField from './FormField.vue'
import { pushToast } from './toast'

const props = withDefaults(defineProps<{ value: string; label: string; multiline?: boolean }>(), { multiline: false })
const { t } = useI18n()
const copied = ref(false)
const box = ref<HTMLInputElement | HTMLTextAreaElement | null>(null)

function selectAll(e: FocusEvent): void {
  ;(e.target as HTMLInputElement | HTMLTextAreaElement).select()
}

// Fallback for plain-HTTP hubs, where navigator.clipboard does not exist.
function legacyCopy(): boolean {
  if (!box.value) return false
  box.value.select()
  try {
    return document.execCommand('copy')
  } catch {
    return false
  } finally {
    window.getSelection()?.removeAllRanges()
  }
}

let timer: ReturnType<typeof setTimeout> | undefined

function clearTimer(): void {
  if (timer !== undefined) clearTimeout(timer)
  timer = undefined
}

onBeforeUnmount(clearTimer)

async function copy(): Promise<void> {
  let ok = false
  try {
    if (navigator.clipboard) {
      await navigator.clipboard.writeText(props.value)
      ok = true
    } else {
      ok = legacyCopy()
    }
  } catch {
    ok = legacyCopy()
  }
  if (!ok) {
    pushToast({ kind: 'error', message: t('common.copyFailed') })
    return
  }
  copied.value = true
  clearTimer()
  timer = setTimeout(() => {
    copied.value = false
    timer = undefined
  }, 2000)
}
</script>

<template>
  <FormField v-slot="f" :label="label">
    <div class="copy">
      <textarea
        v-if="multiline"
        :id="f.id"
        ref="box"
        class="textarea copy__text"
        readonly
        rows="3"
        :value="value"
        @focus="selectAll"
      />
      <input v-else :id="f.id" ref="box" class="input copy__text mono" readonly :value="value" @focus="selectAll" />
      <button type="button" class="btn" @click="copy">{{ copied ? t('common.copied') : t('common.copy') }}</button>
    </div>
  </FormField>
</template>

<style scoped>
.copy {
  display: flex;
  gap: var(--ovp-space-2);
  align-items: flex-start;
}

.copy__text {
  flex: 1;
  min-width: 0;
}
</style>
