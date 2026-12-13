import { loadFailureGuard } from '../persistSafety';
import { whenHydrated } from '../whenHydrated';

function fakeStore(hydrated: boolean, name = 'ovp.test.whenHydrated') {
  let listener: (() => void) | null = null;
  return {
    persist: {
      getOptions: () => ({ name }),
      hasHydrated: () => hydrated,
      onFinishHydration: (fn: () => void) => {
        listener = fn;
        return () => {
          listener = null;
        };
      },
    },
    finish: () => {
      hydrated = true;
      listener?.();
    },
  };
}

describe('whenHydrated', () => {
  it('resolves at once for a hydrated store', async () => {
    await expect(whenHydrated(fakeStore(true))).resolves.toBeUndefined();
  });

  it('waits for hydration to finish', async () => {
    const store = fakeStore(false);
    let done = false;
    const wait = whenHydrated(store).then(() => {
      done = true;
    });
    await Promise.resolve();
    expect(done).toBe(false);
    store.finish();
    await wait;
    expect(done).toBe(true);
  });

  it('also resolves when the stored value could not be loaded', async () => {
    const name = 'ovp.test.whenHydrated.broken';
    const store = fakeStore(false, name);
    const wait = whenHydrated(store);
    // What zustand does when a migrate throws: the store is never marked hydrated.
    loadFailureGuard(name)(undefined)(undefined, new Error('broken'));
    await expect(wait).resolves.toBeUndefined();
  });
});
