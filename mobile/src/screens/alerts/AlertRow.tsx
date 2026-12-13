import { useTranslation } from 'react-i18next';
import { Pressable, View } from 'react-native';
import Swipeable from 'react-native-gesture-handler/ReanimatedSwipeable';

import type { Alert } from '@/api/types';
import { alertDetail } from '@/data/alertText';
import { isAckable, SEVERITY_KEYS } from '@/data/alertsModel';
import { useAgo } from '@/format/useNow';
import { useTheme } from '@/theme/ThemeProvider';
import { severityColor } from '@/theme/tokens';
import { AppText, SeverityBadge } from '@/ui';

export interface AlertRowProps {
  alert: Alert;
  /** The signed-in user may acknowledge (canAck); the row also has to be ackable. */
  canAck: boolean;
  /** This row's acknowledgement is on its way to the hub. */
  acking: boolean;
  onAck: (id: number) => void;
  onOpen: (id: number) => void;
}

/**
 * One alert. Operators swipe left to reveal "Acknowledge"; the same action is
 * offered to screen readers as an accessibility action, since swiping is not.
 * The text under the title is phrased in the app language from the alert's
 * facts (alertDetail), not the hub's English detail.
 */
export function AlertRow({ alert, canAck, acking, onAck, onOpen }: AlertRowProps) {
  const { t, i18n } = useTranslation();
  const { colors, spacing } = useTheme();
  const firing = alert.resolved_at === null;
  const ago = useAgo(firing ? alert.fired_at : alert.resolved_at);
  const when = firing ? t('alerts.firingSince', { ago }) : t('alerts.resolvedAgo', { ago });
  const device = alert.device_name || t('alerts.hubProbe');
  const detail = alertDetail(alert, t, i18n.language);
  const ackable = canAck && isAckable(alert);
  const acked = alert.acked_by !== '' ? t('alerts.ackedBy', { user: alert.acked_by }) : '';
  // The label replaces the children's text for screen readers, so it carries
  // everything the row shows, the acknowledgement included.
  const label = [
    t('alerts.rowA11y', { severity: t(SEVERITY_KEYS[alert.severity]), title: alert.title, device, when }),
    detail,
    acked,
  ]
    .filter((part) => part !== '')
    .join(t('overview.a11ySeparator'));

  const row = (
    <Pressable
      testID={`alert-row-${alert.id}`}
      onPress={() => onOpen(alert.id)}
      accessibilityRole="button"
      accessibilityLabel={label}
      accessibilityHint={t('alerts.rowHint')}
      accessibilityActions={ackable ? [{ name: 'ack', label: t('alerts.ack') }] : undefined}
      onAccessibilityAction={(event) => {
        if (ackable && !acking && event.nativeEvent.actionName === 'ack') onAck(alert.id);
      }}
      style={{ flexDirection: 'row', backgroundColor: colors.surface }}
    >
      <View style={{ width: 4, backgroundColor: severityColor(colors, alert.severity) }} />
      <View style={{ flex: 1, padding: spacing.md, gap: spacing.xs }}>
        <View style={{ flexDirection: 'row', alignItems: 'center', justifyContent: 'space-between', gap: spacing.sm }}>
          <SeverityBadge severity={alert.severity} />
          <AppText variant="caption" tone="secondary">
            {when}
          </AppText>
        </View>
        <AppText variant="body" weight="600">
          {alert.title}
        </AppText>
        {detail !== '' ? (
          <AppText variant="footnote" tone="secondary" numberOfLines={2}>
            {detail}
          </AppText>
        ) : null}
        <AppText variant="footnote" tone="secondary">
          {device}
        </AppText>
        {acked !== '' ? (
          <AppText variant="footnote" tone="success">
            {acked}
          </AppText>
        ) : null}
      </View>
    </Pressable>
  );

  // Always the same element tree, swipeable or not: swapping a Swipeable-wrapped
  // row for a bare one when it is acknowledged would remount the row and drop
  // the screen reader's focus right after its ack action.
  return (
    <Swipeable
      enabled={ackable}
      friction={2}
      rightThreshold={40}
      renderRightActions={ackable ? (_progress, _translation, methods) => (
        <Pressable
          accessibilityRole="button"
          accessibilityLabel={t('alerts.ack')}
          accessibilityState={{ disabled: acking }}
          disabled={acking}
          onPress={() => {
            methods.close();
            onAck(alert.id);
          }}
          style={{ width: 112, alignItems: 'center', justifyContent: 'center', backgroundColor: colors.tint }}
        >
          <AppText tone="onTint" weight="600">
            {t('alerts.ack')}
          </AppText>
        </Pressable>
      ) : undefined}
    >
      {row}
    </Swipeable>
  );
}
