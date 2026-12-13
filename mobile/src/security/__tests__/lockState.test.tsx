import { act, renderHook } from '@testing-library/react-native';
import { AccessibilityInfo } from 'react-native';

import { usePrefs } from '@/stores/prefs';
import { resetStores } from '@/test/fixtures';

import { __resetLockForTests, useLock } from '../lockStore';
import { announceUnlessLocked, isAppObscured, useAppObscured } from '../lockState';

let announce: jest.SpyInstance;
let announceWithOptions: jest.SpyInstance;

beforeEach(async () => {
  await resetStores();
  __resetLockForTests();
  announce = jest.spyOn(AccessibilityInfo, 'announceForAccessibility').mockImplementation(() => {});
  announceWithOptions = jest
    .spyOn(AccessibilityInfo, 'announceForAccessibilityWithOptions')
    .mockImplementation(() => {});
});

afterEach(() => {
  jest.restoreAllMocks();
});

describe('isAppObscured', () => {
  it('follows the lock screen and the cover', () => {
    expect(isAppObscured()).toBe(false);
    usePrefs.getState().setBiometricLock(true);
    expect(isAppObscured()).toBe(true); // cold
    useLock.getState().unlock();
    expect(isAppObscured()).toBe(false);
    useLock.getState().markBackground({ wall: 1, elapsed: 1 });
    expect(isAppObscured()).toBe(true); // covered while away
    useLock.getState().markForeground(false);
    expect(isAppObscured()).toBe(false);
  });
});

describe('useAppObscured', () => {
  it('re-renders when the lock changes', async () => {
    usePrefs.getState().setBiometricLock(true);
    const { result } = await renderHook(() => useAppObscured());
    expect(result.current).toBe(true);
    await act(async () => useLock.getState().unlock());
    expect(result.current).toBe(false);
    await act(async () => useLock.getState().lock());
    expect(result.current).toBe(true);
  });
});

describe('announceUnlessLocked', () => {
  it('announces while the app is in use', () => {
    announceUnlessLocked('Offline');
    announceUnlessLocked('Acknowledged', { queue: true });
    expect(announce).toHaveBeenCalledWith('Offline');
    expect(announceWithOptions).toHaveBeenCalledWith('Acknowledged', { queue: true });
  });

  it('stays silent behind the lock screen and the cover', () => {
    usePrefs.getState().setBiometricLock(true);
    announceUnlessLocked('Offline');
    useLock.getState().unlock();
    useLock.getState().markBackground({ wall: 1, elapsed: 1 });
    announceUnlessLocked('Acknowledged', { queue: true });
    expect(announce).not.toHaveBeenCalled();
    expect(announceWithOptions).not.toHaveBeenCalled();
  });
});
