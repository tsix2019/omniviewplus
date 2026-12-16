import AsyncStorage from '@react-native-async-storage/async-storage';
import { renderHook, waitFor } from '@testing-library/react-native';

import { resetStores } from '@/test/fixtures';

import { useStoresHydrated } from '../hydration';
import { MAX_WIDGET_DEVICES, restorePrefs, usePrefs } from '../prefs';

beforeEach(async () => {
  await resetStores();
});

describe('prefs store', () => {
  it('defaults to following the system without an app lock', () => {
    expect(usePrefs.getState().themeMode).toBe('system');
    expect(usePrefs.getState().language).toBe('system');
    expect(usePrefs.getState().biometricLock).toBe(false);
  });

  it('has push off, daily update checks and no widget devices by default', () => {
    expect(usePrefs.getState()).toMatchObject({
      pushEnabled: false,
      pushMinSeverity: 'warning',
      pushPrivacy: 'full',
      pushOngoing: true,
      updateAutoCheck: true,
      updateMirror: '',
      widgetDevices: {},
      // Background widget updates only once the user turns them on (review M4).
      widgetBackgroundRefresh: false,
    });
  });

  it('persists changes', async () => {
    usePrefs.getState().setThemeMode('dark');
    usePrefs.getState().setLanguage('zh-CN');
    usePrefs.getState().setBiometricLock(true);
    usePrefs.getState().setPushEnabled(true);
    usePrefs.getState().setPushMinSeverity('critical');
    usePrefs.getState().setPushPrivacy('generic');
    usePrefs.getState().setPushOngoing(false);
    usePrefs.getState().setUpdateAutoCheck(false);
    usePrefs.getState().setUpdateMirror(' https://mirror.example.com ');
    usePrefs.getState().toggleWidgetDevice('h1', 3);
    usePrefs.getState().setWidgetBackgroundRefresh(true);
    expect(usePrefs.getState()).toMatchObject({ themeMode: 'dark', language: 'zh-CN', biometricLock: true });

    const persisted = JSON.parse((await AsyncStorage.getItem('ovp.prefs.v1')) ?? '{}');
    expect(persisted.state).toEqual({
      themeMode: 'dark',
      language: 'zh-CN',
      biometricLock: true,
      pushEnabled: true,
      pushMinSeverity: 'critical',
      pushPrivacy: 'generic',
      pushOngoing: false,
      updateAutoCheck: false,
      updateMirror: 'https://mirror.example.com',
      widgetDevices: { h1: [3] },
      widgetBackgroundRefresh: true,
    });
  });

  it('keeps up to four widget devices per hub', () => {
    const prefs = usePrefs.getState();
    for (let id = 1; id <= MAX_WIDGET_DEVICES; id++) expect(prefs.toggleWidgetDevice('h1', id)).toBe(true);
    expect(usePrefs.getState().toggleWidgetDevice('h1', 99)).toBe(false);
    expect(usePrefs.getState().toggleWidgetDevice('h2', 99)).toBe(true);
    expect(usePrefs.getState().toggleWidgetDevice('h1', 2)).toBe(true);
    expect(usePrefs.getState().widgetDevices).toEqual({ h1: [1, 3, 4], h2: [99] });
    usePrefs.getState().forgetWidgetHub('h1');
    expect(usePrefs.getState().widgetDevices).toEqual({ h2: [99] });
  });

  it('refuses widget device ids that a restore would drop (review M6)', () => {
    for (const id of [0, -1, 1.5, Number.NaN, Number.MAX_SAFE_INTEGER + 1]) {
      expect(usePrefs.getState().toggleWidgetDevice('h1', id)).toBe(false);
    }
    expect(usePrefs.getState().widgetDevices).toEqual({});
  });

  it('drops a hub whose last widget device is removed', () => {
    usePrefs.getState().toggleWidgetDevice('h1', 1);
    usePrefs.getState().toggleWidgetDevice('h1', 1);
    expect(usePrefs.getState().widgetDevices).toEqual({});
  });

  it('keeps every app language across a restart (p5-03 A17)', async () => {
    for (const language of ['zh-TW', 'ja', 'zh-CN', 'en', 'system'] as const) {
      // Start from another value so the restore, not the leftover state, decides.
      usePrefs.setState({ language: language === 'system' ? 'en' : 'system' });
      await AsyncStorage.setItem('ovp.prefs.v1', JSON.stringify({ state: { language }, version: 1 }));
      await usePrefs.persist.rehydrate();
      expect([language, usePrefs.getState().language]).toEqual([language, language]);
    }
    const current = usePrefs.getState();
    expect(restorePrefs({ language: 'zh-HK' }, { ...current, language: 'ja' }).language).toBe('ja');
    expect(restorePrefs({ language: 'fr' }, { ...current, language: 'system' }).language).toBe('system');
  });

  it('restores the app lock only from a stored boolean', () => {
    const current = usePrefs.getState(); // the defaults
    expect(restorePrefs({ biometricLock: true }, current).biometricLock).toBe(true);
    expect(restorePrefs({ biometricLock: false }, { ...current, biometricLock: true }).biometricLock).toBe(false);
    expect(restorePrefs({ biometricLock: 'yes' }, current).biometricLock).toBe(false);
    expect(restorePrefs({ themeMode: 'dark' }, current)).toMatchObject({
      themeMode: 'dark',
      language: 'system',
      biometricLock: false,
    });
  });

  it('restores the plan 4 preferences and keeps the defaults for damaged values', () => {
    const defaults = usePrefs.getState();
    expect(
      restorePrefs(
        {
          pushEnabled: true,
          pushMinSeverity: 'info',
          pushPrivacy: 'generic',
          pushOngoing: false,
          updateAutoCheck: false,
          updateMirror: 'https://mirror.example.com',
          widgetDevices: { h1: [1, 2], h2: [7] },
          widgetBackgroundRefresh: true,
        },
        defaults,
      ),
    ).toMatchObject({
      widgetBackgroundRefresh: true,
      pushEnabled: true,
      pushMinSeverity: 'info',
      pushPrivacy: 'generic',
      pushOngoing: false,
      updateAutoCheck: false,
      updateMirror: 'https://mirror.example.com',
      widgetDevices: { h1: [1, 2], h2: [7] },
    });
    expect(
      restorePrefs(
        {
          pushEnabled: 'yes',
          pushMinSeverity: 'loud',
          pushPrivacy: 'none',
          pushOngoing: 1,
          updateAutoCheck: null,
          updateMirror: 42,
          widgetDevices: [1, 2],
          widgetBackgroundRefresh: 'on',
        },
        defaults,
      ),
    ).toMatchObject({
      widgetBackgroundRefresh: false,
      pushEnabled: false,
      pushMinSeverity: 'warning',
      pushPrivacy: 'full',
      pushOngoing: true,
      updateAutoCheck: true,
      updateMirror: '',
      widgetDevices: {},
    });
  });

  it('restores only well-formed widget device lists', () => {
    const defaults = usePrefs.getState();
    const restored = restorePrefs(
      { widgetDevices: { h1: [1, 1, 2, -3, 2.5, '4', 5, 6, 7], h2: 'x', h3: [], h4: [9] } },
      defaults,
    );
    expect(restored.widgetDevices).toEqual({ h1: [1, 2, 5, 6], h4: [9] });
  });
});

describe('useStoresHydrated', () => {
  it('becomes true once both stores have read AsyncStorage', async () => {
    const { result } = await renderHook(() => useStoresHydrated());
    await waitFor(() => expect(result.current).toBe(true));
  });
});
