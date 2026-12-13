import { usePrefs } from '@/stores/prefs';
import { resetStores } from '@/test/fixtures';

import { whenUnobscured } from '../lockState';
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
