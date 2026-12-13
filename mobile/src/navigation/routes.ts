import type { PairingTarget } from '@/connect/pairingUri';
import type { HubRecord, HubsState } from '@/stores/hubs';

/** Route paths shared by all app plans. */
export const routes = {
  start: '/',
  connect: '/connect',
  connectScan: '/connect/scan',
  connectManual: '/connect/manual',
  connectPair: '/connect/pair',
  overview: '/overview',
  alerts: '/alerts',
  attention: '/attention',
  settings: '/settings',
} as const;

export type RoutePath = (typeof routes)[keyof typeof routes];

type HubList = Pick<HubsState, 'hubs' | 'activeHubId'>;

function activeOf(state: HubList): HubRecord | undefined {
  return state.hubs.find((h) => h.id === state.activeHubId);
}

/** Where the start screen goes once the stores are loaded. */
export function startRoute(state: HubList): typeof routes.overview | typeof routes.connect {
  const active = activeOf(state);
  return active && !active.signedOut ? routes.overview : routes.connect;
}

/** The hub to return to when the user leaves the add-hub flow. */
export function fallbackHub(state: HubList): HubRecord | null {
  const active = activeOf(state);
  if (active && !active.signedOut) return active;
  return state.hubs.find((h) => !h.signedOut) ?? null;
}

/**
 * The pairing confirmation for a scanned QR code, with the same parameters as
 * an ovp://pair link: u (address), c (code) and k (key, P4-e). The key only
 * travels in memory to the confirmation screen; it is never shown or stored.
 */
export function pairHref(target: PairingTarget): {
  pathname: typeof routes.connectPair;
  params: { u: string; c: string; k: string };
} {
  return { pathname: routes.connectPair, params: { u: target.baseUrl, c: target.code, k: target.key } };
}
