import { focusManager, onlineManager } from '@tanstack/react-query';
import * as Network from 'expo-network';
import { useSyncExternalStore } from 'react';
import { AppState } from 'react-native';

let installed = false;

/**
 * Tells TanStack Query when the phone is offline (queries pause and cached
 * data stays on screen) and when the app is in the foreground (stale queries
 * refetch on return). Safe to call more than once. Other code that needs the
 * app state subscribes to AppState itself; it must not replace these listeners.
 */
export function installNetworkManagers(): void {
  if (installed) return;
  installed = true;

  onlineManager.setEventListener((setOnline) => {
    let heard = false;
    // isConnected is missing while the state is unknown; treat that as online.
    const apply = (state: Network.NetworkState) => setOnline(state.isConnected !== false);
    const subscription = Network.addNetworkStateListener((state) => {
      heard = true;
      apply(state);
    });
    // The first reading must not overwrite a newer event that arrived meanwhile.
    Network.getNetworkStateAsync().then(
      (state) => {
        if (!heard) apply(state);
      },
      () => {},
    );
    return () => subscription.remove();
  });

  focusManager.setEventListener((setFocused) => {
    const subscription = AppState.addEventListener('change', (status) => setFocused(status === 'active'));
    return () => subscription.remove();
  });
}

// Module-level so React keeps one subscription: a new subscribe function on
// every render would drop the last listener, which makes TanStack tear down
// and restart the expo-network listener, and its first reading could then
// overwrite a newer state.
const subscribeOnline = (onChange: () => void) => onlineManager.subscribe(onChange);
const readOnline = () => onlineManager.isOnline();

/** Whether TanStack Query currently considers the phone online. */
export function useOnline(): boolean {
  return useSyncExternalStore(subscribeOnline, readOnline);
}
