import AsyncStorage from '@react-native-async-storage/async-storage';

import { isStoreLoaded } from '@/stores/persistSafety';

import {
  __resetUpdateStatusForTests,
  autoCheckDue,
  AUTO_CHECK_INTERVAL_MS,
  isValidMirror,
  restoreUpdateStatus,
  useUpdateStatus,
} from '../store';

beforeEach(async () => {
  __resetUpdateStatusForTests();
  await AsyncStorage.clear();
});

describe('update status', () => {
  it('checks at most once a day and never when switched off', () => {
    expect(autoCheckDue(true, 0, 1)).toBe(true);
    expect(autoCheckDue(true, 1000, 1000 + AUTO_CHECK_INTERVAL_MS - 1)).toBe(false);
    expect(autoCheckDue(true, 1000, 1000 + AUTO_CHECK_INTERVAL_MS)).toBe(true);
    expect(autoCheckDue(false, 0, 1e13)).toBe(false);
  });

  it('checks again when the clock moved back before the last check', () => {
    expect(autoCheckDue(true, 5_000_000, 4_000_000)).toBe(true);
  });

  it('records checks and persists them', async () => {
    expect(useUpdateStatus.getState()).toMatchObject({ lastCheckAt: 0, latestVersion: null });
    useUpdateStatus.getState().recordCheck(5, '1.3.0');
    expect(useUpdateStatus.getState()).toMatchObject({ lastCheckAt: 5, latestVersion: '1.3.0' });
    const persisted = JSON.parse((await AsyncStorage.getItem('ovp.update.v1')) ?? '{}');
    expect(persisted.state).toEqual({ lastCheckAt: 5, latestVersion: '1.3.0' });
  });

  it('restores only a valid time and version', () => {
    const current = { lastCheckAt: 0, latestVersion: null };
    expect(restoreUpdateStatus({ lastCheckAt: 7, latestVersion: '0.6.0' }, current)).toEqual({
      lastCheckAt: 7,
      latestVersion: '0.6.0',
    });
    expect(restoreUpdateStatus({ lastCheckAt: -1, latestVersion: 'v0.6.0' }, current)).toEqual(current);
    expect(restoreUpdateStatus({ lastCheckAt: 'x', latestVersion: 3 }, current)).toEqual(current);
    expect(restoreUpdateStatus(null, current)).toEqual(current);
  });

  it('counts as loaded after reading storage', async () => {
    await useUpdateStatus.persist.rehydrate();
    expect(isStoreLoaded(useUpdateStatus)).toBe(true);
  });
});

describe('isValidMirror', () => {
  it('accepts an empty mirror or an http(s) prefix', () => {
    expect(isValidMirror('')).toBe(true);
    expect(isValidMirror('  ')).toBe(true);
    expect(isValidMirror('https://mirror.example.com/')).toBe(true);
    expect(isValidMirror('https://mirror.example.com/gh/')).toBe(true);
    expect(isValidMirror('http://10.0.0.2:8080')).toBe(true);
    expect(isValidMirror('https://[fd00::1]:8443')).toBe(true);
    expect(isValidMirror('ftp://x')).toBe(false);
    expect(isValidMirror('mirror.example.com')).toBe(false);
  });

  it('refuses credentials, queries, fragments and whitespace (preflight B8)', () => {
    expect(isValidMirror('https://user:pass@mirror.example.com')).toBe(false);
    expect(isValidMirror('https://user@mirror.example.com')).toBe(false);
    expect(isValidMirror('https://mirror.example.com/?token=1')).toBe(false);
    expect(isValidMirror('https://mirror.example.com/#x')).toBe(false);
    expect(isValidMirror('https://mirror .example.com')).toBe(false);
    expect(isValidMirror('https://mirror.example.com/a b')).toBe(false);
    expect(isValidMirror('https://')).toBe(false);
    expect(isValidMirror('https://:443')).toBe(false);
    expect(isValidMirror('https://mirror.example.com:99999')).toBe(false);
  });
});
