import { renderHook, waitFor } from '@testing-library/react-native';
import * as SecureStore from 'expo-secure-store';

import { resetStores } from '@/test/fixtures';

import { useStoresHydrated } from '../hydration';
import { LOCK_MIRROR_KEY, loadLockMirror, setLockMirror, useLockMirror } from '../lockMirror';

const store = SecureStore as unknown as Record<'getItemAsync' | 'setItemAsync' | 'deleteItemAsync', jest.Mock>;

beforeEach(async () => {
  await resetStores();
});

describe('the app-lock mirror in secure storage (P4-q)', () => {
  it('reads "on" from secure storage', async () => {
    await SecureStore.setItemAsync(LOCK_MIRROR_KEY, '1');
    useLockMirror.setState({ loaded: false, enabled: false });
    await loadLockMirror();
    expect(useLockMirror.getState()).toMatchObject({ loaded: true, enabled: true, readFailed: false });
  });

  it('reads nothing stored as off', async () => {
    useLockMirror.setState({ loaded: false, enabled: true });
    await loadLockMirror();
    expect(useLockMirror.getState()).toMatchObject({ loaded: true, enabled: false, readFailed: false });
  });

  it('counts as loaded, off, when it cannot be read', async () => {
    store.getItemAsync.mockRejectedValueOnce(new Error('keystore'));
    useLockMirror.setState({ loaded: false, enabled: false });
    await loadLockMirror();
    expect(useLockMirror.getState()).toMatchObject({ loaded: true, enabled: false, readFailed: true });
  });

  it('writes and clears the mirror', async () => {
    await expect(setLockMirror(true)).resolves.toBe(true);
    expect(await SecureStore.getItemAsync(LOCK_MIRROR_KEY)).toBe('1');
    expect(useLockMirror.getState().enabled).toBe(true);

    await expect(setLockMirror(false)).resolves.toBe(true);
    expect(await SecureStore.getItemAsync(LOCK_MIRROR_KEY)).toBeNull();
    expect(useLockMirror.getState().enabled).toBe(false);
  });

  it('keeps its state when secure storage cannot be written', async () => {
    await setLockMirror(true);
    store.deleteItemAsync.mockRejectedValueOnce(new Error('keystore'));
    await expect(setLockMirror(false)).resolves.toBe(false);
    expect(useLockMirror.getState().enabled).toBe(true);

    store.setItemAsync.mockRejectedValueOnce(new Error('keystore'));
    await setLockMirror(false);
    await expect(setLockMirror(true)).resolves.toBe(false);
    expect(useLockMirror.getState().enabled).toBe(false);
  });
});

describe('useStoresHydrated with the mirror', () => {
  it('waits for the mirror before the app is drawn', async () => {
    useLockMirror.setState({ loaded: false });
    const { result } = await renderHook(() => useStoresHydrated());
    await waitFor(() => expect(result.current).toBe(false));
    await loadLockMirror();
    await waitFor(() => expect(result.current).toBe(true));
  });
});
