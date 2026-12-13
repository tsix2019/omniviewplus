import AsyncStorage from '@react-native-async-storage/async-storage';
import { renderHook } from '@testing-library/react-native';

import { whenHubsHydrated } from '@/connect/actions';
import { hubRecord, resetStores } from '@/test/fixtures';

import { useHubs } from '../hubs';
import { useStoresHydrated } from '../hydration';
import { isStoreLoaded } from '../persistSafety';
import { usePrefs } from '../prefs';

const HUBS_KEY = 'ovp.hubs.v1';
const PREFS_KEY = 'ovp.prefs.v1';
const SECRET = 'do-not-log-this-value';

let consoleSpies: jest.SpyInstance[];

beforeEach(async () => {
  await resetStores();
  consoleSpies = (['log', 'info', 'warn', 'error', 'debug'] as const).map((name) =>
    jest.spyOn(console, name).mockImplementation(() => {}),
  );
});

afterEach(() => {
  for (const spy of consoleSpies) {
    for (const call of spy.mock.calls) expect(JSON.stringify(call)).not.toContain(SECRET);
    spy.mockRestore();
  }
  useHubs.persist.setOptions({ version: 1, migrate: undefined });
});

function stored(state: unknown, version = 1): string {
  return JSON.stringify({ state, version });
}

describe('a damaged hub list', () => {
  it('treats unparsable JSON as nothing stored and still finishes loading', async () => {
    useHubs.setState({ hubs: [hubRecord('h1')], activeHubId: 'h1' });
    await AsyncStorage.setItem(HUBS_KEY, `{"state":{"hubs":[${SECRET}`);
    await useHubs.persist.rehydrate();
    expect(useHubs.persist.hasHydrated()).toBe(true);
    expect(isStoreLoaded(useHubs)).toBe(true);
    expect(useHubs.getState().hubs).toEqual([hubRecord('h1')]);
  });

  it('starts empty when the storage itself cannot be read', async () => {
    // The AsyncStorage double's getItem is already a jest.fn; a spy would replace its implementation on restore.
    (AsyncStorage.getItem as jest.Mock).mockRejectedValueOnce(new Error(SECRET));
    await useHubs.persist.rehydrate();
    expect(isStoreLoaded(useHubs)).toBe(true);
    expect(useHubs.getState().hubs).toEqual([]);
  });

  it('drops values of the wrong shape and keeps the valid records', async () => {
    const good = hubRecord('h1');
    await AsyncStorage.setItem(
      HUBS_KEY,
      stored({
        hubs: [good, { ...good, id: 'bad id/' }, { ...good, id: 'h3', user: null }, SECRET, null],
        activeHubId: 'h1',
      }),
    );
    await useHubs.persist.rehydrate();
    expect(useHubs.getState().hubs).toEqual([good]);
    expect(useHubs.getState().activeHubId).toBe('h1');

    await AsyncStorage.setItem(HUBS_KEY, stored({ hubs: SECRET, activeHubId: 7 }));
    await useHubs.persist.rehydrate();
    expect(useHubs.getState().hubs).toEqual([]);
    expect(useHubs.getState().activeHubId).toBeNull();

    await AsyncStorage.setItem(HUBS_KEY, JSON.stringify(SECRET));
    await useHubs.persist.rehydrate();
    expect(useHubs.getState().hubs).toEqual([]);
  });

  it('counts a failing migration as loaded and keeps the defaults', async () => {
    await AsyncStorage.setItem(HUBS_KEY, stored({ hubs: [hubRecord('h1')], activeHubId: 'h1' }, 0));
    useHubs.persist.setOptions({
      migrate: () => {
        throw new Error(SECRET);
      },
    });
    await useHubs.persist.rehydrate();
    expect(useHubs.persist.hasHydrated()).toBe(false);
    expect(isStoreLoaded(useHubs)).toBe(true);
    expect(useHubs.getState().hubs).toEqual([]);
    await expect(whenHubsHydrated()).resolves.toBeUndefined();
  });

  it('lets the app start after a failed load', async () => {
    await AsyncStorage.setItem(HUBS_KEY, stored({ hubs: [], activeHubId: null }, 0));
    useHubs.persist.setOptions({
      migrate: () => {
        throw new Error('broken migration');
      },
    });
    const pending = useHubs.persist.rehydrate();
    const { result } = await renderHook(() => useStoresHydrated());
    await pending;
    await renderHook(() => undefined); // flush
    expect(result.current).toBe(true);
  });

  it('a later successful load clears the failure', async () => {
    await AsyncStorage.setItem(HUBS_KEY, stored({ hubs: [], activeHubId: null }, 0));
    useHubs.persist.setOptions({
      migrate: () => {
        throw new Error('broken migration');
      },
    });
    await useHubs.persist.rehydrate();
    expect(isStoreLoaded(useHubs)).toBe(true);
    useHubs.persist.setOptions({ migrate: undefined });
    await AsyncStorage.setItem(HUBS_KEY, stored({ hubs: [hubRecord('h2')], activeHubId: 'h2' }));
    await useHubs.persist.rehydrate();
    expect(useHubs.persist.hasHydrated()).toBe(true);
    expect(useHubs.getState().hubs).toEqual([hubRecord('h2')]);
  });
});

describe('damaged preferences', () => {
  it('fall back to the defaults', async () => {
    await AsyncStorage.setItem(PREFS_KEY, stored({ themeMode: SECRET, language: 42 }));
    await usePrefs.persist.rehydrate();
    expect(usePrefs.getState().themeMode).toBe('system');
    expect(usePrefs.getState().language).toBe('system');

    await AsyncStorage.setItem(PREFS_KEY, '{not json');
    await usePrefs.persist.rehydrate();
    expect(isStoreLoaded(usePrefs)).toBe(true);
  });

  it('keep valid values', async () => {
    await AsyncStorage.setItem(PREFS_KEY, stored({ themeMode: 'dark', language: 'zh-CN' }));
    await usePrefs.persist.rehydrate();
    expect(usePrefs.getState().themeMode).toBe('dark');
    expect(usePrefs.getState().language).toBe('zh-CN');
  });
});
