<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import CopyField from '@/components/CopyField.vue'
import GlassCard from '@/components/GlassCard.vue'
import HintBox from '@/components/p2/HintBox.vue'
import { pushToast } from '@/components/toast'
import { notifyError } from '@/composables/useErrorText'
import { claudeCodeCommand, docsUrl, endpointFor, loadMcpSettings, saveMcpSettings, type McpSettings } from '@/models/mcpSettings'
import { useAuthStore } from '@/stores/auth'

const { t, locale } = useI18n()
const auth = useAuthStore()
const isAdmin = computed(() => auth.atLeast('admin'))
const settings = ref<McpSettings>({ enabled: false, endpoint: '' })
const loaded = ref(false)
const failed = ref(false)
const saving = ref(false)

const endpoint = computed(() => endpointFor(settings.value, window.location.origin))
const command = computed(() => claudeCodeCommand(endpoint.value))
const docs = computed(() => docsUrl(String(locale.value)))

onMounted(async () => {
  if (!isAdmin.value) return
  try {
    settings.value = await loadMcpSettings()
    loaded.value = true
  } catch {
    failed.value = true
  }
})

async function toggle(event: Event): Promise<void> {
  const box = event.target as HTMLInputElement
  saving.value = true
  try {
    settings.value = await saveMcpSettings(box.checked)
    pushToast({ kind: 'success', message: settings.value.enabled ? t('mcp.enabledNow') : t('mcp.disabledNow') })
  } catch (err) {
    box.checked = settings.value.enabled
    notifyError(err)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <GlassCard v-if="isAdmin" :title="t('mcp.title')">
    <p class="muted">{{ t('mcp.description') }}</p>
    <HintBox v-if="failed" kind="error" :message="t('mcp.loadFailed')" />
    <label class="check">
      <input type="checkbox" data-test="mcp-enabled" :checked="settings.enabled" :disabled="!loaded || saving" @change="toggle" />
      {{ t('mcp.enable') }}
    </label>
    <CopyField :label="t('mcp.endpoint')" :value="endpoint" data-test="mcp-endpoint" />
    <CopyField :label="t('mcp.command')" :value="command" multiline data-test="mcp-command" />
    <p class="muted">{{ t('mcp.tokenHint') }}</p>
    <p class="muted">{{ t('mcp.notOnStatusDomains') }}</p>
    <a class="link" :href="docs" target="_blank" rel="noopener noreferrer">{{ t('mcp.docs') }}</a>
  </GlassCard>
</template>
