import AsyncStorage from '@react-native-async-storage/async-storage';
import { renderHook, waitFor } from '@testing-library/react-native';

import { resetStores } from '@/test/fixtures';

import { useStoresHydrated } from '../hydration';
import { usePrefs } from '../prefs';

beforeEach(async () => {
  await resetStores();
});

describe('prefs store', () => {
  it('defaults to following the system', () => {
    expect(usePrefs.getState().themeMode).toBe('system');
    expect(usePrefs.getState().language).toBe('system');
  });

  it('persists changes', async () => {
    usePrefs.getState().setThemeMode('dark');
    usePrefs.getState().setLanguage('zh-CN');
    expect(usePrefs.getState()).toMatchObject({ themeMode: 'dark', language: 'zh-CN' });

    const persisted = JSON.parse((await AsyncStorage.getItem('ovp.prefs.v1')) ?? '{}');
    expect(persisted.state).toEqual({ themeMode: 'dark', language: 'zh-CN' });
  });
});

describe('useStoresHydrated', () => {
  it('becomes true once both stores have read AsyncStorage', async () => {
    const { result } = await renderHook(() => useStoresHydrated());
    await waitFor(() => expect(result.current).toBe(true));
  });
});
