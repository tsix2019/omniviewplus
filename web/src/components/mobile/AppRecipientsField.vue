<script setup lang="ts">
import { computed, onMounted, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { apiFetch } from '@/api/client'
import type { Page, User } from '@/api/types'
import { ALL_USERS } from '@/models/channels'
import { formatUserIds, parseUserIds } from '@/models/mobilePairing'
import { useAuthStore } from '@/stores/auth'

// The recipients (user_ids) of an app channel, as the form value of a userIds
// field: ALL_USERS, or comma-separated ids. An administrator ticks users from
// the user list. Operators cannot list users, so they (and an administrator
// whose list failed to load) type the ids; the hint gives their own id.
const props = withDefaults(defineProps<{ modelValue: string; label: string; error?: string }>(), { error: '' })
const emit = defineEmits<{ 'update:modelValue': [value: string] }>()
const { t } = useI18n()
const auth = useAuthStore()

const id = useId()
const idsId = `${id}-ids`
const hintId = `${id}-hint`
const errorId = `${id}-error`

const mode = ref<'all' | 'some'>(props.modelValue === ALL_USERS ? 'all' : 'some')
const text = ref(props.modelValue === ALL_USERS ? '' : props.modelValue)
const users = ref<User[] | null>(null)
const loaded = ref(false)
const chosen = computed(() => (props.modelValue === ALL_USERS ? [] : (parseUserIds(props.modelValue) ?? [])))
const describedby = computed(() => [auth.user ? hintId : '', props.error ? errorId : ''].filter((s) => s !== '').join(' ') || undefined)

watch(
  () => props.modelValue,
  (v) => {
    mode.value = v === ALL_USERS ? 'all' : 'some'
    text.value = v === ALL_USERS ? '' : v
  },
)

onMounted(async () => {
  if (auth.atLeast('admin')) {
    try {
      users.value = (await apiFetch<Page<User>>('GET', '/api/v1/users', undefined, { silent: true })).items
    } catch {
      users.value = null
    }
  }
  loaded.value = true
})

function setMode(m: 'all' | 'some'): void {
  mode.value = m
  if (m === 'all') emit('update:modelValue', ALL_USERS)
  else emit('update:modelValue', users.value ? formatUserIds(chosen.value) : text.value)
}

function toggle(uid: number, on: boolean): void {
  const ids = new Set(chosen.value)
  if (on) ids.add(uid)
  else ids.delete(uid)
  emit('update:modelValue', formatUserIds([...ids].sort((a, b) => a - b)))
}

function onText(v: string): void {
  text.value = v
  emit('update:modelValue', v)
}
</script>

<template>
  <fieldset class="recipients">
    <legend class="recipients__legend">{{ label }}</legend>
    <label class="check">
      <input type="radio" :name="id" value="all" :checked="mode === 'all'" @change="setMode('all')" />
      {{ t('appChannel.allUsers') }}
    </label>
    <label class="check">
      <input type="radio" :name="id" value="some" :checked="mode === 'some'" @change="setMode('some')" />
      {{ t('appChannel.someUsers') }}
    </label>
    <template v-if="mode === 'some' && loaded">
      <div v-if="users" class="recipients__users" role="group" :aria-label="t('appChannel.someUsers')">
        <label v-for="u in users" :key="u.id" class="check">
          <input
            type="checkbox"
            :value="String(u.id)"
            :checked="chosen.includes(u.id)"
            @change="toggle(u.id, ($event.target as HTMLInputElement).checked)"
          />
          {{ u.username }}
        </label>
      </div>
      <div v-else class="recipients__users">
        <label class="recipients__label" :for="idsId">{{ t('appChannel.userIds') }}</label>
        <input
          :id="idsId"
          type="text"
          class="input mono"
          autocomplete="off"
          :value="text"
          :aria-describedby="describedby"
          :aria-invalid="error !== ''"
          @input="onText(($event.target as HTMLInputElement).value)"
        />
        <p v-if="auth.user" :id="hintId" class="recipients__hint">
          {{ t(auth.atLeast('admin') ? 'appChannel.usersLoadFailed' : 'appChannel.userIdsHint', { id: auth.user.id }) }}
        </p>
      </div>
    </template>
    <p v-if="error" :id="errorId" class="recipients__error" role="alert">{{ error }}</p>
  </fieldset>
</template>

<style scoped>
.recipients {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
  margin: 0;
  padding: 0;
  border: 0;
}

.recipients__legend,
.recipients__label {
  padding: 0;
  margin-bottom: 6px;
  font-size: var(--ovp-text-sm);
  font-weight: var(--ovp-weight-medium);
}

.recipients__users {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding-inline-start: var(--ovp-space-5);
}

.recipients__hint {
  font-size: var(--ovp-text-xs);
  color: var(--ovp-text-2);
}

.recipients__error {
  font-size: var(--ovp-text-xs);
  color: var(--ovp-crit);
}
</style>
