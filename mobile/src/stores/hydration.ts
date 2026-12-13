import { useEffect, useState } from 'react';

import { useHubs } from './hubs';
import { isStoreLoaded, onStoreLoaded } from './persistSafety';
import { usePrefs } from './prefs';

function allHydrated(): boolean {
  return isStoreLoaded(useHubs) && isStoreLoaded(usePrefs);
}

/**
 * True once the persisted stores have been read from AsyncStorage. A store
 * whose stored value could not be read or migrated counts as read: it keeps
 * its defaults, so a damaged value cannot keep the app blank.
 */
export function useStoresHydrated(): boolean {
  const [ready, setReady] = useState(allHydrated);

  useEffect(() => {
    const check = () => setReady(allHydrated());
    const offHubs = onStoreLoaded(useHubs, check);
    const offPrefs = onStoreLoaded(usePrefs, check);
    check();
    return () => {
      offHubs();
      offPrefs();
    };
  }, []);

  return ready;
}
