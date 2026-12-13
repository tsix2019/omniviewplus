import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Linking } from 'react-native';

import { isApiError } from '@/api/errors';
import type { StatusPage } from '@/api/types';
import { fetchStatusPages } from '@/data/fetchers';
import { keys } from '@/data/keys';
import { useHubQuery } from '@/data/useHubQuery';
import { statusPageUrl } from '@/navigation/links';
import { useActiveHub } from '@/stores/hubs';
import { Card, EmptyState, ErrorState, ListRow, Screen, SkeletonList } from '@/ui';

function pagePath(page: StatusPage): string {
  return page.domain !== '' ? page.domain : `/status/${page.slug}`;
}

/** Read-only list; pages are edited in the web panel. Published pages open in the browser. */
export default function StatusPagesScreen() {
  const { t } = useTranslation();
  const hub = useActiveHub();
  const query = useHubQuery(keys.statusPages(), fetchStatusPages);

  let body: ReactNode;
  if (query.data) {
    body =
      query.data.items.length === 0 ? (
        <EmptyState title={t('statusPages.empty')} />
      ) : (
        <Card padded={false}>
          {query.data.items.map((page) => (
            <ListRow
              key={page.id}
              title={page.title}
              subtitle={pagePath(page)}
              value={page.published ? t('statusPages.published') : t('statusPages.draft')}
              onPress={
                page.published && hub ? () => void Linking.openURL(statusPageUrl(hub.baseUrl, page.slug)) : undefined
              }
              accessibilityHint={page.published ? t('statusPages.openHint') : undefined}
            />
          ))}
        </Card>
      );
  } else if (isApiError(query.error) && query.error.status === 403) {
    body = <EmptyState title={t('statusPages.forbidden')} />;
  } else if (query.isError) {
    body = <ErrorState error={query.error} onRetry={() => void query.refetch()} />;
  } else {
    body = <SkeletonList rows={3} />;
  }

  return (
    <Screen bottomInset={false} refreshing={query.isRefetching} onRefresh={() => void query.refetch()}>
      {body}
    </Screen>
  );
}
