import { useEffect, useState } from 'react';

import { useHubs } from './hubs';
import { ensureLockMirrorLoading, useLockMirror } from './lockMirror';
import { isStoreLoaded, onStoreLoaded } from './persistSafety';
import { usePrefs } from './prefs';

// The app lock's secure-storage mirror (P4-q) is read with the stores, so the
// lock is decided before anything is drawn.
ensureLockMirrorLoading();

function allHydrated(): boolean {
  return isStoreLoaded(useHubs) && isStoreLoaded(usePrefs) && useLockMirror.getState().loaded;
}

/**
 * True once the persisted stores have been read from AsyncStorage, and the
 * app-lock mirror from secure storage. A store whose stored value could not be
 * read or migrated counts as read: it keeps its defaults, so a damaged value
 * cannot keep the app blank.
 */
export function useStoresHydrated(): boolean {
  const [ready, setReady] = useState(allHydrated);

  useEffect(() => {
    const check = () => setReady(allHydrated());
    const offHubs = onStoreLoaded(useHubs, check);
    const offPrefs = onStoreLoaded(usePrefs, check);
    const offMirror = useLockMirror.subscribe(check);
    check();
    return () => {
      offHubs();
      offPrefs();
      offMirror();
    };
  }, []);

  return ready;
}
