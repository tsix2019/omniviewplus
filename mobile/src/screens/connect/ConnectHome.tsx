import { router } from 'expo-router';
import { useTranslation } from 'react-i18next';

import { fallbackHub, routes } from '@/navigation/routes';
import { useActiveHub, useHubs } from '@/stores/hubs';
import { AppText, Banner, Button, Screen } from '@/ui';

export default function ConnectHome() {
  const { t } = useTranslation();
  const active = useActiveHub();
  const fallback = useHubs(fallbackHub);

  return (
    <Screen>
      {active?.signedOut ? (
        <Banner
          tone="warning"
          title={t('connect.reauthTitle')}
          message={t('connect.reauthMessage', { name: active.name })}
        />
      ) : null}
      <AppText variant="body" tone="secondary">
        {t('connect.subtitle')}
      </AppText>
      <Button label={t('connect.scan')} onPress={() => router.push(routes.connectScan)} />
      <Button variant="secondary" label={t('connect.manual')} onPress={() => router.push(routes.connectManual)} />
      <AppText variant="footnote" tone="secondary">
        {t('connect.oidcHint')}
      </AppText>
      {fallback ? (
        <Button
          variant="plain"
          label={t('common.cancel')}
          onPress={() => {
            useHubs.getState().setActiveHub(fallback.id);
            router.dismissTo(routes.overview);
          }}
        />
      ) : null}
    </Screen>
  );
}
