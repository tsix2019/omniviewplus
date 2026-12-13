import { useEffect, useRef, useState } from 'react';
import { AppState } from 'react-native';

import { cacheOwner, currentOwner } from '@/data/owner';
import { getSessionToken, useActiveHub, useHubs } from '@/stores/hubs';

import { buildUrl } from './client';
import { openHubStream, type HubStream, type StreamEvent, type StreamState } from './stream';

export function streamUrl(baseUrl: string, topics: readonly string[]): string {
  return buildUrl(baseUrl, '/api/v1/stream', { topics: topics.join(',') });
}

/**
 * Subscribes to SSE topics of the active hub. The connection exists only
 * while the app is in the foreground; it is closed when the app goes to the
 * background and reopened when it returns. It is also reopened when the
 * hub's owner changes (another user, or a new install at the same address):
 * a stream belongs to the session that opened it, and its events never reach
 * the next owner (p4-03 Tasks 4-5 review N1).
 */
export function useHubStream(topics: readonly string[], onEvent: (event: StreamEvent) => void): StreamState {
  const hub = useActiveHub();
  const hubId = hub && !hub.signedOut ? hub.id : null;
  const baseUrl = hub?.baseUrl ?? null;
  // The full owner tag of @/data/owner: base URL, instance id and user id.
  const owner = hub && !hub.signedOut ? cacheOwner(hub) : null;
  const topicKey = topics.join(',');
  const [state, setState] = useState<StreamState>('closed');

  const handler = useRef(onEvent);
  useEffect(() => {
    handler.current = onEvent;
  });

  useEffect(() => {
    if (!hubId || !baseUrl || !owner || topicKey === '') return;

    let stream: HubStream | null = null;
    let disposed = false;
    // A closed stream still reports 'closed' a moment later; only the newest
    // stream may set the state.
    let generation = 0;
    const open = () => {
      if (stream || disposed) return;
      const current = ++generation;
      stream = openHubStream({
        url: streamUrl(baseUrl, topicKey.split(',')),
        // Signs out a signed-in hub that has no token (review I1).
        getToken: () => getSessionToken(hubId),
        // Until the effect re-runs after an owner change, the old stream may
        // still deliver: drop those events.
        onEvent: (event) => {
          if (currentOwner(useHubs.getState().hubs, hubId) === owner) handler.current(event);
        },
        onState: (next) => {
          if (current === generation) setState(next);
        },
        // Ignored unless sentToken is still the hub's token (preflight C1).
        // The stream has stopped either way, so when the hub stays signed in
        // connect again with its current token (review M1).
        onUnauthorized: (sentToken) => {
          void useHubs
            .getState()
            .signOutHub(hubId, sentToken)
            .then((signedOut) => {
              const hub = useHubs.getState().hubs.find((h) => h.id === hubId);
              if (signedOut || !hub || hub.signedOut || current !== generation) return;
              close();
              if (AppState.currentState !== 'background') open();
            });
        },
      });
    };
    const close = () => {
      if (!stream) return;
      generation += 1;
      stream.close();
      stream = null;
      setState('closed');
    };

    // 'unknown' (not reported yet) and 'inactive' count as the foreground.
    if (AppState.currentState !== 'background') open();
    const subscription = AppState.addEventListener('change', (next) => {
      if (next === 'active') open();
      else if (next === 'background') close();
    });
    return () => {
      disposed = true;
      subscription.remove();
      close();
    };
  }, [hubId, baseUrl, owner, topicKey]);

  return hubId && topicKey !== '' ? state : 'closed';
}
