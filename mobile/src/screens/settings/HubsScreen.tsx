import { router } from 'expo-router';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Alert } from 'react-native';

import { routes } from '@/navigation/routes';
import { announceUnlessLocked } from '@/security/lockState';
import { useHubs, type HubRecord } from '@/stores/hubs';
import { Button, Card, ListRow, Screen } from '@/ui';

import { appLocked, removeHubEverywhere } from './hubActions';

export default function HubsScreen() {
  const { t } = useTranslation();
  const hubs = useHubs((state) => state.hubs);
  const activeId = useHubs((state) => state.activeHubId);
  const [removing, setRemoving] = useState<readonly string[]>([]);

  const select = (hub: HubRecord) => {
    // A signed-out hub must be added again; the add-hub flow replaces its record.
    if (hub.signedOut) {
      router.push(routes.connect);
      return;
    }
    useHubs.getState().setActiveHub(hub.id);
    router.dismissTo(routes.overview);
  };

  const remove = async (hub: HubRecord) => {
    setRemoving((ids) => [...ids, hub.id]);
    // Read now: the record (and its signed-out flag) is gone once forgetHub returns.
    const signedIn = useHubs.getState().hubs.some((h) => h.id === hub.id && !h.signedOut);
    try {
      const result = await removeHubEverywhere(hub);
      if (result.outcome === 'failed') {
        // The hub still accepts this phone's tokens; error may be null (token unreadable).
        Alert.alert(t('hubs.revokeFailedTitle'), t('hubs.revokeFailedMessage'));
      } else if (result.outcome === 'no_session' && signedIn) {
        // Signed in but no token stored (secure storage lost it): the hub was
        // never asked, so the phone may still be listed there.
        Alert.alert(t('hubs.noSessionTitle'), t('hubs.noSessionMessage'));
      } else {
        announceUnlessLocked(t('hubs.removed', { name: hub.name }));
      }
    } finally {
      setRemoving((ids) => ids.filter((id) => id !== hub.id));
    }
  };

  // System dialogs stay above the app lock overlay (P4-h): they name no hub or
  // address, and a button pressed while the app is locked does nothing.
  const confirmRemove = (hub: HubRecord) => {
    Alert.alert(t('hubs.removeTitle'), t('hubs.removeMessage'), [
      { text: t('common.cancel'), style: 'cancel' },
      // When no usable hub is left, the tab layout sends the user to the add-hub flow.
      {
        text: t('hubs.remove'),
        style: 'destructive',
        onPress: () => {
          if (!appLocked()) void remove(hub);
        },
      },
    ]);
  };

  return (
    <Screen bottomInset={false}>
      {hubs.map((hub) => {
        const busy = removing.includes(hub.id);
        // Signed out wins: such a hub can only be added again.
        const state = hub.signedOut ? t('hubs.signedOut') : hub.id === activeId ? t('hubs.current') : undefined;
        return (
          <Card key={hub.id} padded={false}>
            <ListRow
              title={hub.name}
              subtitle={hub.baseUrl}
              value={state}
              onPress={busy ? undefined : () => select(hub)}
              accessibilityHint={
                hub.signedOut ? t('hubs.addAgainHint') : hub.id === activeId ? t('hubs.currentHint') : t('hubs.switchHint')
              }
            />
            {busy ? (
              <ListRow title={t('hubs.removing')} accessibilityLabel={t('hubs.removingA11y', { name: hub.name })} />
            ) : (
              <ListRow
                title={t('hubs.remove')}
                destructive
                chevron={false}
                onPress={() => confirmRemove(hub)}
                accessibilityLabel={t('hubs.removeA11y', { name: hub.name })}
              />
            )}
          </Card>
        );
      })}
      <Button label={t('hubs.add')} variant="secondary" onPress={() => router.push(routes.connect)} />
    </Screen>
  );
}
