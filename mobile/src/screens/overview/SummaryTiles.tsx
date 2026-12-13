import { useTranslation } from 'react-i18next';
import { View } from 'react-native';

import type { OverviewSummary } from '@/api/types';
import { useTheme } from '@/theme/ThemeProvider';
import { StatTile } from '@/ui';

export interface SummaryTilesProps {
  summary: OverviewSummary;
  onAlerts: () => void;
  onProbes: () => void;
}

/**
 * The hub's counts, as the panel shows them. Never-connected devices are
 * neither online nor offline: they appear only as a note on the offline tile.
 */
export function SummaryTiles({ summary, onAlerts, onProbes }: SummaryTilesProps) {
  const { t } = useTranslation();
  const { spacing } = useTheme();
  const cell = { flexBasis: '45%' as const, flexGrow: 1 };
  return (
    <View style={{ flexDirection: 'row', flexWrap: 'wrap', gap: spacing.sm }}>
      <View style={cell}>
        <StatTile
          label={t('overview.tileOnline')}
          value={summary.online}
          tone="success"
          caption={t('overview.tileOfTotal', { count: summary.total })}
        />
      </View>
      <View style={cell}>
        <StatTile
          label={t('overview.tileOffline')}
          value={summary.offline}
          tone={summary.offline > 0 ? 'danger' : 'default'}
          caption={summary.never_connected > 0 ? t('overview.tileNever', { n: summary.never_connected }) : undefined}
        />
      </View>
      <View style={cell}>
        <StatTile
          label={t('overview.tileAlerts')}
          value={summary.firing_alerts}
          tone={summary.firing_alerts > 0 ? 'danger' : 'default'}
          onPress={onAlerts}
          accessibilityHint={t('overview.tileAlertsHint')}
        />
      </View>
      <View style={cell}>
        <StatTile
          label={t('overview.tileProbes')}
          value={summary.failing_probes}
          tone={summary.failing_probes > 0 ? 'warning' : 'default'}
          onPress={onProbes}
          accessibilityHint={t('overview.tileProbesHint')}
        />
      </View>
    </View>
  );
}
