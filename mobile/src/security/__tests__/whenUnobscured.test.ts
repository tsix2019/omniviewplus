import { useLockMirror } from '@/stores/lockMirror';
import { usePrefs } from '@/stores/prefs';
import { resetStores } from '@/test/fixtures';

import { isAppObscured, whenUnobscured } from '../lockState';
import { __resetLockForTests, useLock } from '../lockStore';

beforeEach(async () => {
  await resetStores();
  __resetLockForTests();
});

async function settled(promise: Promise<void>): Promise<boolean> {
  let done = false;
  void promise.then(() => {
    done = true;
  });
  await Promise.resolve();
  await Promise.resolve();
  return done;
}

describe('whenUnobscured', () => {
  it('resolves at once while nothing covers the app', async () => {
    expect(await settled(whenUnobscured())).toBe(true);
  });

  it('waits for the lock screen to go away', async () => {
    usePrefs.getState().setBiometricLock(true); // cold start: locked
    const wait = whenUnobscured();
    expect(await settled(wait)).toBe(false);
    useLock.getState().unlock();
    await expect(wait).resolves.toBeUndefined();
  });

  it('waits while the app is away and covered', async () => {
    usePrefs.getState().setBiometricLock(true);
    useLock.getState().unlock();
    useLock.getState().markBackground({ wall: 1, elapsed: 1 });
    const wait = whenUnobscured();
    expect(await settled(wait)).toBe(false);
    useLock.getState().markForeground(true); // came back after the timeout: locked again
    expect(await settled(wait)).toBe(false);
    useLock.getState().unlock();
    await expect(wait).resolves.toBeUndefined();
  });
});

describe('before the lock state is known (cold start, fail closed)', () => {
  afterEach(() => {
    jest.restoreAllMocks();
  });

  it('counts as obscured until the preferences are loaded', async () => {
    const hydrated = jest.spyOn(usePrefs.persist, 'hasHydrated').mockReturnValue(false);
    expect(isAppObscured()).toBe(true);
    const wait = whenUnobscured();
    expect(await settled(wait)).toBe(false);
    hydrated.mockRestore();
    await usePrefs.persist.rehydrate(); // fires the load listeners
    await expect(wait).resolves.toBeUndefined();
  });

  it('counts as obscured until the secure-storage mirror is read', async () => {
    useLockMirror.setState({ loaded: false });
    expect(isAppObscured()).toBe(true);
    const wait = whenUnobscured();
    expect(await settled(wait)).toBe(false);
    useLockMirror.setState({ loaded: true });
    await expect(wait).resolves.toBeUndefined();
  });

  it('stays obscured when the loaded state turns out to be locked', async () => {
    useLockMirror.setState({ loaded: false });
    const wait = whenUnobscured();
    useLockMirror.setState({ loaded: true, enabled: true }); // cold: locked
    expect(await settled(wait)).toBe(false);
    useLock.getState().unlock();
    await expect(wait).resolves.toBeUndefined();
  });
});
