// Shared test fixtures (p4-02 preflight C4). Only tests import this file; it
// is not a test itself (Jest runs __tests__/ and *.test.* files only).
import AsyncStorage from '@react-native-async-storage/async-storage';

import type { HttpResponse } from '@/api/client';
import { __resetHubsForTests, type HubRecord, type NewHub } from '@/stores/hubs';
import { __resetLockMirrorForTests } from '@/stores/lockMirror';
import { __resetPrefsForTests } from '@/stores/prefs';

/** A hub instance id in the hub's format (32 hex characters). */
export const HUB_INSTANCE_ID = 'f'.repeat(32);

/** A well-formed phone token: `ovp_mob_` and 43 copies of the one-character `fill`. */
export function mobileToken(fill = 'a'): string {
  return 'ovp_mob_' + fill.repeat(43);
}

/** A well-formed widget token: `ovp_wgt_` and 43 copies of the one-character `fill`. */
export function widgetToken(fill = 'a'): string {
  return 'ovp_wgt_' + fill.repeat(43);
}

/** Input for useHubs.addHub; `fill` (one character) makes the tokens differ between sessions. */
export function newHub(baseUrl: string, fill = 'a'): NewHub {
  return {
    baseUrl,
    name: null,
    instanceId: HUB_INSTANCE_ID,
    version: '0.6.0',
    user: { id: 1, username: 'admin', role: 'admin' },
    tokens: { token: mobileToken(fill), widgetToken: widgetToken(fill) },
  };
}

/** A stored hub record, for code that only reads records. */
export function hubRecord(id: string, signedOut = false): HubRecord {
  return {
    id,
    baseUrl: `https://${id}.example.com`,
    name: id,
    instanceId: HUB_INSTANCE_ID,
    version: '0.6.0',
    user: { id: 1, username: 'admin', role: 'admin' },
    addedAt: 1_765_000_000_000,
    signedOut,
  };
}

/** A response for FetchLike/global fetch doubles. Header names are case-insensitive. */
export function fakeResponse(status: number, body?: unknown, headers: Record<string, string> = {}): HttpResponse {
  const lower: Record<string, string> = {};
  for (const [key, value] of Object.entries(headers)) lower[key.toLowerCase()] = value;
  return {
    status,
    headers: { get: (name) => lower[name.toLowerCase()] ?? null },
    text: async () => (body === undefined ? '' : typeof body === 'string' ? body : JSON.stringify(body)),
  };
}

/** Empties the hub and preference stores, AsyncStorage and the secure-store double. */
export async function resetStores(): Promise<void> {
  __resetHubsForTests();
  __resetPrefsForTests();
  await AsyncStorage.clear();
  (jest.requireMock('expo-secure-store') as { __reset(): void }).__reset();
  __resetLockMirrorForTests();
}
