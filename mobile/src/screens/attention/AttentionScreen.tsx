import { router } from 'expo-router';
import { useMemo, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Pressable, View } from 'react-native';

import type { AttentionItem, Severity } from '@/api/types';
import { FreshnessBanner } from '@/components/FreshnessBanner';
import {
  attentionKindKey,
  attentionMessage,
  attentionTarget,
  groupBySeverity,
  normalizeSeverity,
  showsHubDetail,
  sortItems,
  useAttention,
} from '@/data/attention';
import { useAgo } from '@/format/useNow';
import { deviceHref, screenRoutes } from '@/navigation/links';
import { routes } from '@/navigation/routes';
import { useTheme } from '@/theme/ThemeProvider';
import { AppText, Card, EmptyState, ErrorState, Screen, SeverityBadge, SkeletonList } from '@/ui';

const GROUP_KEYS: Record<Severity, string> = {
  critical: 'attention.groupCritical',
  warning: 'attention.groupWarning',
  info: 'attention.groupInfo',
};

function AttentionRow({ item }: { item: AttentionItem }) {
  const { t } = useTranslation();
  const { spacing } = useTheme();
  const message = attentionMessage(item);
  const kindKey = attentionKindKey(item.kind);
  const kindLabel = kindKey ? t(kindKey) : null;
  const text = message ? t(message.key, message.params) : item.detail;
  const hubDetail = message && showsHubDetail(item) ? item.detail : null;
  const target = attentionTarget(item);
  let onPress: (() => void) | undefined;
  if (target.kind === 'device') onPress = () => router.push(deviceHref(target.id));
  else if (target.kind === 'alerts') onPress = () => router.navigate(routes.alerts);
  else if (target.kind === 'probes') onPress = () => router.push(screenRoutes.probes);

  const label = [t(`severity.${normalizeSeverity(item.severity)}`), kindLabel, item.title, text, hubDetail].filter((p): p is string => !!p).join(', ');
  const body = (
    <View style={{ flex: 1, gap: spacing.xxs, paddingVertical: spacing.sm }}>
      {kindLabel ? (
        <AppText variant="caption" tone="secondary">
          {kindLabel}
        </AppText>
      ) : null}
      <AppText variant="body" testID="attention-title">
        {item.title}
      </AppText>
      <AppText variant="footnote" tone="secondary">
        {text}
      </AppText>
      {hubDetail ? (
        <AppText variant="footnote" tone="tertiary">
          {hubDetail}
        </AppText>
      ) : null}
    </View>
  );
  if (!onPress) {
    return (
      <View accessible accessibilityLabel={label} style={{ flexDirection: 'row', minHeight: 48 }}>
        {body}
      </View>
    );
  }
  return (
    <Pressable
      onPress={onPress}
      accessibilityRole="button"
      accessibilityLabel={label}
      style={({ pressed }) => ({ flexDirection: 'row', alignItems: 'center', minHeight: 48, opacity: pressed ? 0.6 : 1 })}
    >
      {body}
      <AppText variant="headline" tone="tertiary" accessible={false} importantForAccessibility="no">
        {'\u203A'}
      </AppText>
    </Pressable>
  );
}

export default function AttentionScreen() {
  const { t } = useTranslation();
  const { spacing } = useTheme();
  const query = useAttention();
  const generated = useAgo(query.data?.generated_at ?? null);
  const groups = useMemo(() => (query.data ? groupBySeverity(sortItems(query.data.items)) : []), [query.data]);
  const [pulling, setPulling] = useState(false);
  const refresh = () => {
    setPulling(true);
    void query.refetch().finally(() => setPulling(false));
  };

  let body: ReactNode;
  if (query.data) {
    body =
      groups.length === 0 ? (
        <EmptyState title={t('attention.emptyTitle')} message={t('attention.emptyMessage')} />
      ) : (
        <>
          <AppText variant="caption" tone="secondary">
            {t('attention.generatedAt', { ago: generated })}
          </AppText>
          {groups.map((g) => (
            <View key={g.severity} style={{ gap: spacing.sm }}>
              <View style={{ flexDirection: 'row', alignItems: 'center', gap: spacing.sm }}>
                <SeverityBadge severity={g.severity} />
                <AppText variant="headline" accessibilityRole="header">
                  {t(GROUP_KEYS[g.severity], { n: g.items.length })}
                </AppText>
              </View>
              <Card>
                {g.items.map((item, index) => (
                  <AttentionRow key={`${item.kind}-${item.device_id ?? 'hub'}-${item.title}-${index}`} item={item} />
                ))}
              </Card>
            </View>
          ))}
        </>
      );
  } else if (query.isError) {
    body = <ErrorState error={query.error} onRetry={refresh} />;
  } else {
    body = <SkeletonList rows={4} />;
  }

  return (
    <Screen testID="attention-screen" bottomInset={false} refreshing={pulling} onRefresh={refresh}>
      <FreshnessBanner updatedAt={query.dataUpdatedAt} isFetching={query.isFetching} isError={query.isError} />
      {body}
    </Screen>
  );
}
