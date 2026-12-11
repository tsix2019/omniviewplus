<script setup lang="ts">
import { nextTick, onBeforeUnmount, useId, useTemplateRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'

const props = withDefaults(defineProps<{ open: boolean; title: string; size?: 'sm' | 'md' | 'lg'; dismissible?: boolean }>(), {
  size: 'md',
  dismissible: true,
})
const emit = defineEmits<{ 'update:open': [value: boolean] }>()
const { t } = useI18n()
const panel = useTemplateRef<HTMLElement>('panel')
const body = useTemplateRef<HTMLElement>('body')
const titleId = useId()
const closeId = `${titleId}-close`
let previous: HTMLElement | null = null

const FOCUSABLE =
  'a[href], button:not([disabled]), input:not([disabled]):not([type="hidden"]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])'

function focusables(root: HTMLElement | null): HTMLElement[] {
  return root ? Array.from(root.querySelectorAll<HTMLElement>(FOCUSABLE)) : []
}

watch(
  () => props.open,
  async (open) => {
    if (open) {
      previous = document.activeElement instanceof HTMLElement ? document.activeElement : null
      await nextTick()
      const target = focusables(body.value)[0] ?? focusables(panel.value)[0] ?? panel.value
      target?.focus()
    } else if (previous) {
      const back = previous
      previous = null
      await nextTick()
      back.focus()
    }
  },
  { immediate: true },
)

onBeforeUnmount(() => {
  previous?.focus()
})

function close(): void {
  if (props.dismissible) emit('update:open', false)
}

function onKeydown(e: KeyboardEvent): void {
  if (e.key === 'Escape') {
    e.stopPropagation()
    close()
    return
  }
  if (e.key !== 'Tab') return
  const items = focusables(panel.value)
  if (items.length === 0) {
    e.preventDefault()
    panel.value?.focus()
    return
  }
  const first = items[0]!
  const last = items[items.length - 1]!
  if (e.shiftKey && document.activeElement === first) {
    e.preventDefault()
    last.focus()
  } else if (!e.shiftKey && document.activeElement === last) {
    e.preventDefault()
    first.focus()
  }
}
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="dialog-backdrop" @mousedown.self="close">
      <div
        ref="panel"
        class="dialog glass glass--strong"
        :class="`dialog--${size}`"
        role="dialog"
        aria-modal="true"
        :aria-labelledby="titleId"
        tabindex="-1"
        @keydown="onKeydown"
      >
        <header class="dialog__head">
          <h2 :id="titleId" class="dialog__title">{{ title }}</h2>
          <button v-if="dismissible" :id="closeId" type="button" class="btn btn--ghost btn--icon" :aria-label="t('common.close')" @click="close">×</button>
        </header>
        <div ref="body" class="dialog__body"><slot /></div>
        <footer v-if="$slots.footer" class="dialog__foot"><slot name="footer" /></footer>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.dialog-backdrop {
  position: fixed;
  inset: 0;
  z-index: 50;
  display: grid;
  place-items: center;
  padding: var(--ovp-space-4);
  background: var(--ovp-overlay);
}

.dialog {
  display: flex;
  flex-direction: column;
  width: 100%;
  max-height: calc(100vh - 2 * var(--ovp-space-4));
  overflow: hidden;
}

.dialog--sm { max-width: 420px; }
.dialog--md { max-width: 560px; }
.dialog--lg { max-width: 820px; }

.dialog__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--ovp-space-3);
  padding: var(--ovp-space-4) var(--ovp-space-5);
  border-bottom: 1px solid var(--ovp-border);
}

.dialog__title {
  font-size: var(--ovp-text-lg);
}

.dialog__body {
  display: flex;
  flex-direction: column;
  gap: var(--ovp-space-4);
  padding: var(--ovp-space-5);
  overflow-y: auto;
}

.dialog__foot {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: var(--ovp-space-2);
  padding: var(--ovp-space-4) var(--ovp-space-5);
  border-top: 1px solid var(--ovp-border);
}

@media (max-width: 719.98px) {
  .dialog-backdrop {
    align-items: end;
    padding: 0;
  }

  .dialog {
    max-width: none;
    max-height: 92vh;
    border-radius: var(--ovp-radius-lg) var(--ovp-radius-lg) 0 0;
  }
}
</style>
