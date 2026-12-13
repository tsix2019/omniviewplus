import { useEffect, useState } from 'react';

import { useHubs } from './hubs';
import { usePrefs } from './prefs';

function allHydrated(): boolean {
  return useHubs.persist.hasHydrated() && usePrefs.persist.hasHydrated();
}

/** True once the persisted stores have been read from AsyncStorage. */
export function useStoresHydrated(): boolean {
  const [ready, setReady] = useState(allHydrated);

  useEffect(() => {
    const check = () => setReady(allHydrated());
    const offHubs = useHubs.persist.onFinishHydration(check);
    const offPrefs = usePrefs.persist.onFinishHydration(check);
    check();
    return () => {
      offHubs();
      offPrefs();
    };
  }, []);

  return ready;
}
