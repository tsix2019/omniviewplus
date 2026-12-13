import AsyncStorage from '@react-native-async-storage/async-storage';
import { renderHook, waitFor } from '@testing-library/react-native';

import { resetStores } from '@/test/fixtures';

import { useStoresHydrated } from '../hydration';
import { restorePrefs, usePrefs } from '../prefs';

beforeEach(async () => {
  await resetStores();
});

describe('prefs store', () => {
  it('defaults to following the system without an app lock', () => {
    expect(usePrefs.getState().themeMode).toBe('system');
    expect(usePrefs.getState().language).toBe('system');
    expect(usePrefs.getState().biometricLock).toBe(false);
  });

  it('persists changes', async () => {
    usePrefs.getState().setThemeMode('dark');
    usePrefs.getState().setLanguage('zh-CN');
    usePrefs.getState().setBiometricLock(true);
    expect(usePrefs.getState()).toMatchObject({ themeMode: 'dark', language: 'zh-CN', biometricLock: true });

    const persisted = JSON.parse((await AsyncStorage.getItem('ovp.prefs.v1')) ?? '{}');
    expect(persisted.state).toEqual({ themeMode: 'dark', language: 'zh-CN', biometricLock: true });
  });

  it('restores the app lock only from a stored boolean', () => {
    const current = { themeMode: 'system', language: 'system', biometricLock: false } as const;
    expect(restorePrefs({ biometricLock: true }, current).biometricLock).toBe(true);
    expect(restorePrefs({ biometricLock: false }, { ...current, biometricLock: true }).biometricLock).toBe(false);
    expect(restorePrefs({ biometricLock: 'yes' }, current).biometricLock).toBe(false);
    expect(restorePrefs({ themeMode: 'dark' }, current)).toEqual({ themeMode: 'dark', language: 'system', biometricLock: false });
  });
});

describe('useStoresHydrated', () => {
  it('becomes true once both stores have read AsyncStorage', async () => {
    const { result } = await renderHook(() => useStoresHydrated());
    await waitFor(() => expect(result.current).toBe(true));
  });
});
