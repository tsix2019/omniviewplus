import { Redirect, useLocalSearchParams, type Href } from 'expo-router';
import { useEffect, useMemo } from 'react';
import { View } from 'react-native';

import { alertHref, hubForInstance, parseIdParam } from '@/navigation/links';
import { routes } from '@/navigation/routes';
import { useAppObscured } from '@/security/lockState';
import { useHubs } from '@/stores/hubs';
import { useStoresHydrated } from '@/stores/hydration';
import { useTheme } from '@/theme/ThemeProvider';

function first(value: string | string[] | undefined): string | null {
  const v = Array.isArray(value) ? value[0] : value;
  return v ? v : null;
}

/**
 * ovp://open-alert?hub=<instance id>&alert=<id> (Live Activities): switch to
 * that hub, then open the alert. Nothing happens while the app lock covers the
 * app (P4-h): the hub switch and the redirect wait for the unlock. An unknown
 * hub, or one the user is signed out of, goes to the start screen.
 */
export default function OpenAlertScreen() {
  const params = useLocalSearchParams<{ hub?: string; alert?: string }>();
  const hydrated = useStoresHydrated();
  const obscured = useAppObscured();
  const hubs = useHubs((s) => s.hubs);
  const activeHubId = useHubs((s) => s.activeHubId);
  const { colors } = useTheme();

  const instanceId = first(params.hub);
  const alertId = parseIdParam(first(params.alert) ?? undefined);
  const target = useMemo(() => (instanceId ? hubForInstance({ hubs }, instanceId) : null), [hubs, instanceId]);
  const go = hydrated && !obscured;
  // The redirect waits until the target hub is the active one, so the alert
  // screen never loads the alert id from the previously active hub.
  const switched = target === null || activeHubId === target.id;

  useEffect(() => {
    if (go && target && !switched) useHubs.getState().setActiveHub(target.id);
  }, [go, target, switched]);

  if (!go || !switched) return <View style={{ flex: 1, backgroundColor: colors.background }} />;
  const href = target ? (alertId ? alertHref(alertId) : routes.alerts) : routes.start;
  return <Redirect href={href as Href} />;
}
