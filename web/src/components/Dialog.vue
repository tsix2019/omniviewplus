<script lang="ts">
import { openDialogCount } from './modal'

// Module-level state shared by every open Dialog: the stack decides which one
// handles keys, the counter keeps body scrolling locked until the last closes.
interface Entry {
  panel: () => HTMLElement | null
  close: () => void
}

const stack: Entry[] = []
let scrollLocks = 0
let savedOverflow = ''

const FOCUSABLE =
  'a[href], button:not([disabled]), input:not([disabled]):not([type="hidden"]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])'

function focusables(root: HTMLElement | null): HTMLElement[] {
  return root ? Array.from(root.querySelectorAll<HTMLElement>(FOCUSABLE)) : []
}

function onDocKeydown(e: KeyboardEvent): void {
  // A handler deeper in the page (an open menu, a field) already used the key.
  if (e.defaultPrevented) return
  const top = stack[stack.length - 1]
  if (!top) return
  if (e.key === 'Escape') {
    e.stopPropagation()
    top.close()
    return
  }
  if (e.key !== 'Tab') return
  const panel = top.panel()
  if (!panel) return
  const items = focusables(panel)
  if (items.length === 0) {
    e.preventDefault()
    panel.focus()
    return
  }
  const first = items[0]!
  const last = items[items.length - 1]!
  const active = document.activeElement
  const outside = !(active instanceof Node) || !panel.contains(active) || active === panel
  if (outside) {
    e.preventDefault()
    ;(e.shiftKey ? last : first).focus()
  } else if (e.shiftKey && active === first) {
    e.preventDefault()
    last.focus()
  } else if (!e.shiftKey && active === last) {
    e.preventDefault()
    first.focus()
  }
}

function onDocFocusin(e: FocusEvent): void {
  const panel = stack[stack.length - 1]?.panel()
  if (!panel || !(e.target instanceof Node) || panel.contains(e.target)) return
  // Toasts sit outside the inert shell and must stay reachable.
  if (e.target instanceof Element && e.target.closest('.toasts')) return
  const target = focusables(panel)[0] ?? panel
  target.focus()
}

function pushDialog(entry: Entry): void {
  if (stack.length === 0) {
    document.addEventListener('keydown', onDocKeydown)
    document.addEventListener('focusin', onDocFocusin)
  }
  stack.push(entry)
  openDialogCount.value = stack.length
  if (scrollLocks++ === 0) {
    savedOverflow = document.body.style.overflow
    document.body.style.overflow = 'hidden'
  }
}

function popDialog(entry: Entry): void {
  const i = stack.indexOf(entry)
  if (i < 0) return
  stack.splice(i, 1)
  openDialogCount.value = stack.length
  if (stack.length === 0) {
    document.removeEventListener('keydown', onDocKeydown)
    document.removeEventListener('focusin', onDocFocusin)
  }
  if (--scrollLocks === 0) document.body.style.overflow = savedOverflow
}
</script>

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

const entry: Entry = { panel: () => panel.value, close }
let registered = false

function register(): void {
  if (registered) return
  registered = true
  pushDialog(entry)
}

function unregister(): void {
  if (!registered) return
  registered = false
  popDialog(entry)
}

watch(
  () => props.open,
  async (open) => {
    if (open) {
      register()
      previous = document.activeElement instanceof HTMLElement ? document.activeElement : null
      await nextTick()
      const target =
        panel.value?.querySelector<HTMLElement>('[data-autofocus]') ?? focusables(body.value)[0] ?? focusables(panel.value)[0] ?? panel.value
      target?.focus()
    } else {
      unregister()
      if (previous) {
        const back = previous
        previous = null
        await nextTick()
        back.focus()
      }
    }
  },
  { immediate: true },
)

onBeforeUnmount(() => {
  unregister()
  // The app shell is still inert until the render that follows this unmount;
  // focusing inside it now would be ignored.
  const back = previous
  previous = null
  if (back) void nextTick(() => back.focus())
})

function close(): void {
  if (props.dismissible) emit('update:open', false)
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
