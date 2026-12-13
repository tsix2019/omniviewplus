import { useTranslation } from 'react-i18next';

import type { Alert, Severity } from '@/api/types';
import { useAgo } from '@/format/useNow';
import { ListRow, SeverityBadge } from '@/ui';

const SEVERITY_KEYS = {
  info: 'severity.info',
  warning: 'severity.warning',
  critical: 'severity.critical',
} as const satisfies Record<Severity, string>;

export interface AlertSummaryRowProps {
  alert: Alert;
  onPress: () => void;
}

/** One alert in a short list: severity, title, state and age. Screen readers hear the severity too. */
export function AlertSummaryRow({ alert, onPress }: AlertSummaryRowProps) {
  const { t } = useTranslation();
  const firing = alert.resolved_at === null;
  const ago = useAgo(firing ? alert.fired_at : alert.resolved_at);
  const when = firing ? t('alerts.firingSince', { ago }) : t('alerts.resolvedAgo', { ago });
  return (
    <ListRow
      leading={<SeverityBadge severity={alert.severity} />}
      title={alert.title}
      subtitle={when}
      onPress={onPress}
      accessibilityLabel={t('device.alertA11y', { severity: t(SEVERITY_KEYS[alert.severity]), title: alert.title, when })}
    />
  );
}
