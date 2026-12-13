import { router } from 'expo-router';
import { useCallback, useEffect, useRef, useState } from 'react';

import { apiErrorParams } from '@/api/errorKey';
import { isApiError } from '@/api/errors';
import { routes } from '@/navigation/routes';

import type { ConnectResult } from './actions';
import { connectErrorKey, type ConnectMode } from './errors';

export interface ConnectError {
  /** Language-pack key (errors.*). */
  key: string;
  /** Interpolation values for the key, e.g. {{minutes}} of errors.locked. */
  params: { seconds: number; minutes: number };
}

export interface ConnectAttempt {
  busy: boolean;
  error: ConnectError | null;
  /** A 429 asked to wait (Retry-After) and the time has not passed: keep submitting disabled (preflight B7). */
  waiting: boolean;
  /**
   * Paired, but the previous session of the same address could not be revoked
   * on the hub (outcome 'failed', with or without an error). The screen must
   * show the notice and leave only through finish().
   */
  revokeFailed: boolean;
  /** Runs one attempt; resolves to the thrown error, or null after success. Ignored while busy or waiting. */
  run(mode: ConnectMode, action: () => Promise<ConnectResult>): Promise<unknown>;
  /** Leaves the add-hub flow for the tabs. */
  finish(): void;
  clearError(): void;
}

// setTimeout overflows above 2^31 - 1 ms; the hub's lockout is 15 minutes.
const MAX_WAIT_SECONDS = 24 * 60 * 60;

/** Busy, error, Retry-After and re-pair state shared by the manual and pairing screens. */
export function useConnectAttempt(): ConnectAttempt {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ConnectError | null>(null);
  const [waiting, setWaiting] = useState(false);
  const [revokeFailed, setRevokeFailed] = useState(false);
  // Refs as well as state: a second press can arrive before the re-render.
  const running = useRef(false);
  const blocked = useRef(false);
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(
    () => () => {
      if (timer.current) clearTimeout(timer.current);
    },
    [],
  );

  const finish = useCallback(() => router.dismissTo(routes.overview), []);
  const clearError = useCallback(() => setError(null), []);

  const run = useCallback(
    async (mode: ConnectMode, action: () => Promise<ConnectResult>): Promise<unknown> => {
      if (running.current || blocked.current) return null;
      running.current = true;
      setBusy(true);
      setError(null);
      try {
        const result = await action();
        if (result.revoke.outcome === 'failed') setRevokeFailed(true);
        else finish();
        return null;
      } catch (err) {
        setError({ key: connectErrorKey(err, mode), params: apiErrorParams(err) });
        const wait = isApiError(err) && err.status === 429 ? (err.retryAfter ?? 0) : 0;
        if (wait > 0) {
          blocked.current = true;
          setWaiting(true);
          if (timer.current) clearTimeout(timer.current);
          timer.current = setTimeout(() => {
            blocked.current = false;
            setWaiting(false);
          }, Math.min(wait, MAX_WAIT_SECONDS) * 1000);
        }
        return err;
      } finally {
        running.current = false;
        setBusy(false);
      }
    },
    [finish],
  );

  return { busy, error, waiting, revokeFailed, run, finish, clearError };
}
