import { useIsFocused } from 'expo-router';
import { useCallback, useEffect, useRef } from 'react';

import type { StreamEvent, StreamState } from '@/api/stream';
import { useHubStream } from '@/api/useHubStream';

const NO_TOPICS: readonly string[] = [];

/**
 * Live updates for one screen, on top of p4-02's useHubStream (which owns the
 * token, the backoff and the foreground rule). The stream is open only while
 * the screen is focused, so the app holds at most one of the hub's six
 * streams per user (preflight A9).
 *
 * `onResync` runs whenever the stream opens after the screen may have missed
 * events, so the screen can refetch: after a drop, after a backoff (429
 * too_many_streams, 5xx, P4-l), after the app comes back from the background,
 * when the screen gets the focus back, and when the hub changes. It does not
 * run when the first connect of a focused screen opens straight away: the
 * screen's queries were just fetched.
 *
 * `onEvent` runs for every event; it should parse with ./live.ts and merge
 * with ./liveCache.ts. An exception in it is swallowed (never logged, it may
 * quote the payload) so it cannot drop the stream.
 */
export function useLiveTopics(
  topics: readonly string[],
  onEvent: (event: StreamEvent) => void,
  onResync?: () => void,
): StreamState {
  const focused = useIsFocused();

  const handler = useRef(onEvent);
  const resync = useRef(onResync);
  useEffect(() => {
    handler.current = onEvent;
    resync.current = onResync;
  });

  const deliver = useCallback((event: StreamEvent) => {
    try {
      handler.current(event);
    } catch {
      // A bad event or a merge bug must not end the stream.
    }
  }, []);

  const state = useHubStream(focused ? topics : NO_TOPICS, deliver);

  // True until anything other than "focused, connecting, open" happened. Once
  // false, every open is a reopen and resyncs.
  const pristine = useRef(true);
  useEffect(() => {
    if (!focused) pristine.current = false;
  }, [focused]);

  const last = useRef<StreamState>(state);
  useEffect(() => {
    const previous = last.current;
    last.current = state;
    if (previous === state) return;
    if (state === 'open') {
      if (!pristine.current) resync.current?.();
      pristine.current = false;
    } else if (state !== 'connecting') {
      // reconnecting (a failed attempt or a drop) or closed (ended, blurred, backgrounded).
      pristine.current = false;
    }
  }, [state]);

  return state;
}
