import { create } from 'zustand';
import { persist } from 'zustand/middleware';

import type { Severity } from '@/api/types';
import { LANGUAGES as APP_LANGUAGES, type Language } from '@/i18n';

import { loadFailureGuard, safeJSONStorage } from './persistSafety';

export type ThemeMode = 'system' | 'light' | 'dark';
/** 'system' follows the phone; the others are the app's languages (@/i18n LANGUAGES). */
export type LanguagePref = 'system' | Language;
export type PushPrivacy = 'full' | 'generic';

/** The devices widget shows at most this many devices of a hub. */
export const MAX_WIDGET_DEVICES = 4;

export interface PrefsState {
  themeMode: ThemeMode;
  language: LanguagePref;
  /**
   * The app lock (P4-h): ask for Face ID, Touch ID, a fingerprint or the device
   * passcode on a cold start and after 5 minutes away. An overlay drawn by the
   * app; the tokens themselves carry no OS authentication.
   */
  biometricLock: boolean;
  /** Push notifications switched on by the user (the same for every hub). */
  pushEnabled: boolean;
  pushMinSeverity: Severity;
  pushPrivacy: PushPrivacy;
  /** Live Activity (iOS) or ongoing notification (Android) while a critical alert fires. */
  pushOngoing: boolean;
  /** Check GitHub for a new version at most once a day when the app starts (direct channel only). */
  updateAutoCheck: boolean;
  /** Download mirror prefix, the same meaning as OVP_GITHUB_MIRROR on the hub. Never applied to the API request. */
  updateMirror: string;
  /** Devices of the devices widget, per local hub id; at most MAX_WIDGET_DEVICES each. */
  widgetDevices: Record<string, number[]>;
  /**
   * The user placed a widget and wants it updated in the background. Neither
   * platform API lets the app see whether a widget is placed, so the
   * background task is registered only while this or the ongoing alert needs
   * it (review M4; src/widgets/backgroundTask.ts).
   */
  widgetBackgroundRefresh: boolean;
  setThemeMode(mode: ThemeMode): void;
  setLanguage(language: LanguagePref): void;
  setBiometricLock(enabled: boolean): void;
  setPushEnabled(enabled: boolean): void;
  setPushMinSeverity(severity: Severity): void;
  setPushPrivacy(privacy: PushPrivacy): void;
  setPushOngoing(enabled: boolean): void;
  setUpdateAutoCheck(enabled: boolean): void;
  /** Stores the mirror trimmed; callers check it with isValidMirror (@/update/store) first. */
  setUpdateMirror(mirror: string): void;
  /**
   * Adds or removes a widget device; false (and no change) when the hub
   * already has MAX_WIDGET_DEVICES or the id is not a positive integer.
   */
  toggleWidgetDevice(hubId: string, deviceId: number): boolean;
  forgetWidgetHub(hubId: string): void;
  setWidgetBackgroundRefresh(enabled: boolean): void;
}

const THEME_MODES: readonly ThemeMode[] = ['system', 'light', 'dark'];
// Every app language, so a stored zh-TW or ja survives a restart (p5-03 A17).
const LANGUAGES: readonly LanguagePref[] = ['system', ...APP_LANGUAGES];
const SEVERITIES: readonly Severity[] = ['info', 'warning', 'critical'];
const PUSH_PRIVACY: readonly PushPrivacy[] = ['full', 'generic'];
/** Longer stored mirrors are damaged values, not prefixes anyone typed. */
const MAX_MIRROR_LENGTH = 2048;

type StoredPrefs = Pick<
  PrefsState,
  | 'themeMode'
  | 'language'
  | 'biometricLock'
  | 'pushEnabled'
  | 'pushMinSeverity'
  | 'pushPrivacy'
  | 'pushOngoing'
  | 'updateAutoCheck'
  | 'updateMirror'
  | 'widgetDevices'
  | 'widgetBackgroundRefresh'
>;

const DEFAULTS: StoredPrefs = {
  themeMode: 'system',
  language: 'system',
  biometricLock: false,
  pushEnabled: false,
  pushMinSeverity: 'warning',
  pushPrivacy: 'full',
  pushOngoing: true,
  updateAutoCheck: true,
  updateMirror: '',
  widgetDevices: {},
  widgetBackgroundRefresh: false,
};

function oneOf<T>(allowed: readonly T[], value: unknown, fallback: T): T {
  return allowed.includes(value as T) ? (value as T) : fallback;
}

/** A device id the widget store keeps: the same rule as restoreWidgetDevices. */
function isWidgetDeviceId(id: unknown): id is number {
  return typeof id === 'number' && Number.isSafeInteger(id) && id > 0;
}

function bool(value: unknown, fallback: boolean): boolean {
  return typeof value === 'boolean' ? value : fallback;
}

/**
 * Widget devices as stored: positive integer ids, each once, at most
 * MAX_WIDGET_DEVICES per hub; hubs without a valid id are dropped. Anything
 * that is not an object of arrays keeps the current value.
 */
function restoreWidgetDevices(value: unknown, fallback: Record<string, number[]>): Record<string, number[]> {
  if (typeof value !== 'object' || value === null || Array.isArray(value)) return fallback;
  const out: Record<string, number[]> = {};
  for (const [hubId, ids] of Object.entries(value as Record<string, unknown>)) {
    if (!Array.isArray(ids)) continue;
    const kept: number[] = [];
    for (const id of ids) {
      if (kept.length >= MAX_WIDGET_DEVICES) break;
      if (isWidgetDeviceId(id) && !kept.includes(id)) kept.push(id);
    }
    if (kept.length > 0) out[hubId] = kept;
  }
  return out;
}

/** The persisted preferences; unknown or damaged values keep the current (default) ones. */
export function restorePrefs(persisted: unknown, current: StoredPrefs): StoredPrefs {
  const value = (typeof persisted === 'object' && persisted !== null ? persisted : {}) as Record<string, unknown>;
  const mirror = value.updateMirror;
  return {
    themeMode: oneOf(THEME_MODES, value.themeMode, current.themeMode),
    language: oneOf(LANGUAGES, value.language, current.language),
    biometricLock: bool(value.biometricLock, current.biometricLock),
    pushEnabled: bool(value.pushEnabled, current.pushEnabled),
    pushMinSeverity: oneOf(SEVERITIES, value.pushMinSeverity, current.pushMinSeverity),
    pushPrivacy: oneOf(PUSH_PRIVACY, value.pushPrivacy, current.pushPrivacy),
    pushOngoing: bool(value.pushOngoing, current.pushOngoing),
    updateAutoCheck: bool(value.updateAutoCheck, current.updateAutoCheck),
    updateMirror:
      typeof mirror === 'string' && mirror.length <= MAX_MIRROR_LENGTH ? mirror.trim() : current.updateMirror,
    widgetDevices: restoreWidgetDevices(value.widgetDevices, current.widgetDevices),
    widgetBackgroundRefresh: bool(value.widgetBackgroundRefresh, current.widgetBackgroundRefresh),
  };
}

// Non-secret preferences. Later plans add fields here; zustand merges the
// persisted object over the defaults, so new fields need no migration.
export const usePrefs = create<PrefsState>()(
  persist(
    (set, get) => ({
      ...DEFAULTS,
      setThemeMode: (themeMode) => set({ themeMode }),
      setLanguage: (language) => set({ language }),
      setBiometricLock: (biometricLock) => set({ biometricLock }),
      setPushEnabled: (pushEnabled) => set({ pushEnabled }),
      setPushMinSeverity: (pushMinSeverity) => set({ pushMinSeverity }),
      setPushPrivacy: (pushPrivacy) => set({ pushPrivacy }),
      setPushOngoing: (pushOngoing) => set({ pushOngoing }),
      setUpdateAutoCheck: (updateAutoCheck) => set({ updateAutoCheck }),
      setUpdateMirror: (mirror) => set({ updateMirror: mirror.trim() }),
      toggleWidgetDevice: (hubId, deviceId) => {
        if (!isWidgetDeviceId(deviceId)) return false;
        const all = get().widgetDevices;
        const current = all[hubId] ?? [];
        let next: number[];
        if (current.includes(deviceId)) next = current.filter((id) => id !== deviceId);
        else if (current.length >= MAX_WIDGET_DEVICES) return false;
        else next = [...current, deviceId];
        const widgetDevices = { ...all };
        if (next.length > 0) widgetDevices[hubId] = next;
        else delete widgetDevices[hubId];
        set({ widgetDevices });
        return true;
      },
      forgetWidgetHub: (hubId) => {
        if (!(hubId in get().widgetDevices)) return;
        const widgetDevices = { ...get().widgetDevices };
        delete widgetDevices[hubId];
        set({ widgetDevices });
      },
      setWidgetBackgroundRefresh: (widgetBackgroundRefresh) => set({ widgetBackgroundRefresh }),
    }),
    {
      name: 'ovp.prefs.v1',
      version: 1,
      storage: safeJSONStorage<StoredPrefs>(),
      partialize: (state) => ({
        themeMode: state.themeMode,
        language: state.language,
        biometricLock: state.biometricLock,
        pushEnabled: state.pushEnabled,
        pushMinSeverity: state.pushMinSeverity,
        pushPrivacy: state.pushPrivacy,
        pushOngoing: state.pushOngoing,
        updateAutoCheck: state.updateAutoCheck,
        updateMirror: state.updateMirror,
        widgetDevices: state.widgetDevices,
        widgetBackgroundRefresh: state.widgetBackgroundRefresh,
      }),
      merge: (persisted, current) => ({ ...current, ...restorePrefs(persisted, current) }),
      onRehydrateStorage: loadFailureGuard<PrefsState>('ovp.prefs.v1'),
    },
  ),
);

export function __resetPrefsForTests(): void {
  usePrefs.setState({ ...DEFAULTS, widgetDevices: {} });
}
