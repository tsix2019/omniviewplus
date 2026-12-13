import type { ResponseLike } from '@/push/response';
import type { PushLike } from '@/push/payload';

/** The part of an expo-notifications NotificationResponse the gate reads. */
export interface TapLike extends ResponseLike {
  notification: PushLike & { date: number; request: PushLike['request'] & { identifier: string } };
}

/**
 * The same tap can arrive twice in a row: as the "last notification response"
 * read at start-up and through the response listener. Two deliveries of the
 * same notification and action within this window are one tap.
 */
export const RESPONSE_DEDUPE_MS = 10_000;

export interface ResponseGate {
  /** A response from the listener or from the last-response record. */
  receive(response: TapLike): void;
  /** Whether the root navigator is mounted; responses wait until it is (p4-04 Task 7). */
  setReady(ready: boolean): void;
}

function responseKey(response: TapLike): string {
  const { notification } = response;
  return JSON.stringify([notification.request.identifier, notification.date, response.actionIdentifier]);
}

/**
 * Hands each tap to `handle` once, and only once the app can navigate: on a
 * cold start the tap that launched the app is known before the root navigator
 * has mounted. The ongoing critical-alert notification keeps one identifier
 * and stays in the shade, so a later tap on it (after the window) counts again.
 */
export function createResponseGate(handle: (response: TapLike) => void, now: () => number = Date.now): ResponseGate {
  const seen = new Map<string, number>();
  let pending: TapLike[] = [];
  let ready = false;

  return {
    receive(response) {
      const at = now();
      for (const [key, when] of seen) {
        if (at < when || at - when >= RESPONSE_DEDUPE_MS) seen.delete(key);
      }
      const key = responseKey(response);
      if (seen.has(key)) return;
      seen.set(key, at);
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
