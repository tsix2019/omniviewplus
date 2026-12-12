import { useI18n } from 'vue-i18n'
import type { Silence } from '@/api/types'
import { useOverviewStore } from '@/stores/overview'
import { useProbesStore } from '@/stores/probes'

// useSilenceScope names what a silence applies to, for both silence tables.
// The caller loads the overview and probes stores; a probe that is not
// (or no longer) listed shows as "#<id>".
export function useSilenceScope(): (s: Silence) => string {
  const { t } = useI18n()
  const overview = useOverviewStore()
  const probes = useProbesStore()
  return (s) => {
    switch (s.scope_type) {
      case 'group':
        return t('rules.scope.groupName', { name: s.scope_value })
      case 'device':
        return t('rules.scope.deviceName', { name: overview.deviceName(Number(s.scope_value)) })
      case 'probe':
        return t('silences.scopeProbe', { name: probes.items.find((p) => String(p.id) === s.scope_value)?.name ?? `#${s.scope_value}` })
      default:
        return t('rules.scope.global')
    }
  }
}
