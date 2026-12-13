import type { ResponseLike } from '@/push/response';
import type { PushLike } from '@/push/payload';

/** The part of an expo-notifications NotificationResponse the gate reads. */
export interface TapLike extends ResponseLike {
  notification: PushLike & { date: number; request: PushLike['request'] & { identifier: string } };
}

/**
 * The same tap can arrive twice: as the "last notification response" read at
 * start-up and through the response listener. A delivery from one source is
 * dropped when the other source delivered the same notification and action
 * within this window. The listener itself never repeats a tap, so two
 * deliveries from the same source are two taps (review M1).
 */
export const RESPONSE_DEDUPE_MS = 10_000;

/** Where a response came from: the listener, or the last-response record. */
export type ResponseSource = 'listener' | 'last';

export interface ResponseGate {
  receive(response: TapLike, source: ResponseSource): void;
  /** Whether the root navigator is mounted; responses wait until it is (p4-04 Task 7). */
  setReady(ready: boolean): void;
}

function responseKey(response: TapLike): string {
  const { notification } = response;
  return JSON.stringify([notification.request.identifier, notification.date, response.actionIdentifier]);
}

/**
 * Hands each tap to `handle` once, and only once the app can navigate. The
 * ongoing critical-alert notification keeps one identifier and one date
 * until it is redrawn, and stays in the shade: every tap on it acts.
 */
export function createResponseGate(handle: (response: TapLike) => void, now: () => number = Date.now): ResponseGate {
  // The last delivery of each key not yet matched by the other source.
  const unmatched = new Map<string, { source: ResponseSource; at: number }>();
  let pending: TapLike[] = [];
  let ready = false;

  return {
    receive(response, source) {
      const at = now();
      for (const [key, seen] of unmatched) {
        if (at < seen.at || at - seen.at >= RESPONSE_DEDUPE_MS) unmatched.delete(key);
      }
      const key = responseKey(response);
      const seen = unmatched.get(key);
      if (seen && seen.source !== source) {
        // The same tap from the other source: drop it, once.
        unmatched.delete(key);
        return;
      }
      unmatched.set(key, { source, at });
      if (ready) handle(response);
      else pending.push(response);
    },
    setReady(next) {
      ready = next;
      if (!ready) return;
      const waiting = pending;
      pending = [];
      for (const response of waiting) handle(response);
    },
  };
}
