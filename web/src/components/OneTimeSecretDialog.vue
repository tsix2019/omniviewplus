<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { InstallCommands } from '@/api/types'
import CopyField from './CopyField.vue'
import Dialog from './Dialog.vue'

withDefaults(
  defineProps<{ open: boolean; title: string; secret: string; secretLabel: string; install?: InstallCommands | null; note?: string }>(),
  { install: null, note: '' },
)
const emit = defineEmits<{ 'update:open': [value: boolean] }>()
const { t } = useI18n()
</script>

<template>
  <Dialog :open="open" :title="title" size="lg" :dismissible="false" @update:open="(v) => emit('update:open', v)">
    <p class="notice notice--warn">{{ t('secret.onceWarning') }}</p>
    <p v-if="note" class="muted">{{ note }}</p>
    <CopyField :value="secret" :label="secretLabel" />
    <template v-if="install">
      <CopyField :value="install.sh" :label="t('secret.installSh')" multiline />
      <CopyField :value="install.ps1" :label="t('secret.installPs1')" multiline />
    </template>
    <template #footer>
      <button type="button" class="btn btn--primary" @click="emit('update:open', false)">{{ t('common.done') }}</button>
    </template>
  </Dialog>
</template>
