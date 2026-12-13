import { useIsFocused } from 'expo-router';
import { useCallback, useEffect, useRef } from 'react';

import type { StreamEvent, StreamState } from '@/api/stream';
import { useHubStream } from '@/api/useHubStream';

import { errorName } from './live';

const NO_TOPICS: readonly string[] = [];

/**
 * Live updates for one screen, on top of p4-02's useHubStream (which owns the
 * token, the backoff and the foreground rule). The stream is open only while
 * the screen is focused, so the app holds at most one of the hub's six
 * streams per user (preflight A9).
 *
 * `onResync` runs when the screen may show out-of-date data, so it can refetch:
 * - at once when the screen gets the focus back (or first gets it after being
 *   mounted without it). This does not wait for the stream: the hub sends no
 *   event for an acknowledgement, and the stream may be held back by a 429
 *   too_many_streams backoff or stopped for good by a 403/404 (preflight
 *   A9(2), review I1). If the stream then opens straight away, that open does
 *   not refetch a second time;
 * - whenever the stream opens after a drop, after a backoff (429, 5xx, P4-l),
 *   after the app comes back from the background, or after the hub or its
 *   owner changes.
 * It does not run when the first connect of a screen mounted with the focus
 * opens straight away: the screen's queries were just fetched.
 *
 * `onEvent` runs for every event; it should parse with ./live.ts and merge
 * with ./liveCache.ts. An exception in it is swallowed so it cannot drop the
 * stream; development builds warn with the error's type name only, never its
 * message or the payload (review M5).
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
    } catch (err) {
      // A bad event or a merge bug must not end the stream. Development builds
      // name the error type only: the message may quote the payload.
      if (__DEV__) console.warn('live: event handler failed', errorName(err));
    }
  }, []);

  const state = useHubStream(focused ? topics : NO_TOPICS, deliver);

  // True while the screen's data counts as current: since mount (focused) or
  // since the resync on regaining the focus, with nothing but "connecting"
  // happening after it. While false, the next open resyncs.
  const pristine = useRef(true);
  const wasFocused = useRef(focused);
  useEffect(() => {
    const before = wasFocused.current;
    wasFocused.current = focused;
    if (!focused) {
      pristine.current = false;
    } else if (!before) {
      resync.current?.();
      pristine.current = true;
    }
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
