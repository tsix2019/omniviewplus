import { useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Linking } from 'react-native';

import { isApiError } from '@/api/errors';
import type { StatusPage } from '@/api/types';
import { fetchStatusPages } from '@/data/fetchers';
import { keys } from '@/data/keys';
import { useHubQuery } from '@/data/useHubQuery';
import { statusPageUrl } from '@/navigation/links';
import { useActiveHub } from '@/stores/hubs';
import { Banner, Card, EmptyState, ErrorState, ListRow, Screen, SkeletonList } from '@/ui';

/** The hub's public path of a page, as the web panel builds it (publicPath in web/src/models/statusPages.ts). */
function publicPath(page: StatusPage): string {
  return `/status/${encodeURIComponent(page.slug)}`;
}

/**
 * Read-only list; pages are edited in the web panel. Like the web panel, a
 * published page opens on the hub's own address (/status/<slug>), which is
 * also what the row shows; a custom domain is only named (it depends on the
 * user's proxy and DNS).
 */
export default function StatusPagesScreen() {
  const { t } = useTranslation();
  const hub = useActiveHub();
  const query = useHubQuery(keys.statusPages(), fetchStatusPages);
  const [openFailed, setOpenFailed] = useState(false);

  const open = async (url: string) => {
    try {
      await Linking.openURL(url);
      setOpenFailed(false);
    } catch {
      // No browser, or the system refused the address.
      setOpenFailed(true);
    }
  };

  const subtitle = (page: StatusPage): string =>
    page.domain !== ''
      ? [publicPath(page), t('statusPages.customDomain', { domain: page.domain })].join(' · ')
      : publicPath(page);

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
              subtitle={subtitle(page)}
              value={page.published ? t('statusPages.published') : t('statusPages.draft')}
              onPress={page.published && hub ? () => void open(statusPageUrl(hub.baseUrl, page.slug)) : undefined}
              accessibilityHint={page.published ? t('statusPages.openHint') : undefined}
            />
          ))}
        </Card>
      );
  } else if (isApiError(query.error) && query.error.status === 403 && query.error.code === 'forbidden') {
    // Only a missing role; other 403s (password_change_required, read_only_token) explain themselves below.
    body = <EmptyState title={t('statusPages.forbidden')} />;
  } else if (query.isError) {
    body = <ErrorState error={query.error} onRetry={() => void query.refetch()} />;
  } else {
    body = <SkeletonList rows={3} />;
  }

  return (
    <Screen bottomInset={false} refreshing={query.isRefetching} onRefresh={() => void query.refetch()}>
      {openFailed ? <Banner tone="danger" title={t('statusPages.openFailed')} /> : null}
      {body}
    </Screen>
  );
}
