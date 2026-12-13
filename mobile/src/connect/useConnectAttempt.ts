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

export interface ConnectAttemptOptions {
  /**
   * Replaces the default after a successful attempt (leave for the tabs, or
   * set revokeFailed when the previous session could not be revoked).
   */
  onConnected?: (result: ConnectResult) => void;
}

export interface ConnectAttempt {
  busy: boolean;
  /** The last error of an attempt in this mode (pairing and password sign-in keep their own). */
  errorFor(mode: ConnectMode): ConnectError | null;
  /**
   * A 429 in this mode asked to wait (Retry-After) and the time has not
   * passed: keep submitting disabled (preflight B7). The other mode is not
   * affected: a sign-in lockout does not block pairing.
   */
  isWaiting(mode: ConnectMode): boolean;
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
  /** Clears the mode's error, unless it explains a wait that is still running. */
  clearError(mode: ConnectMode): void;
}

// setTimeout overflows above 2^31 - 1 ms; the hub's lockout is 15 minutes.
const MAX_WAIT_SECONDS = 24 * 60 * 60;

type PerMode<T> = Partial<Record<ConnectMode, T>>;

/** Busy, error, Retry-After and re-pair state shared by the manual and pairing screens. */
export function useConnectAttempt(options: ConnectAttemptOptions = {}): ConnectAttempt {
  const [busy, setBusy] = useState(false);
  const [errors, setErrors] = useState<PerMode<ConnectError>>({});
  const [waiting, setWaiting] = useState<PerMode<boolean>>({});
  const [revokeFailed, setRevokeFailed] = useState(false);
  // Refs as well as state: a second press can arrive before the re-render.
  const running = useRef(false);
  const blocked = useRef<PerMode<boolean>>({});
  const timers = useRef<PerMode<ReturnType<typeof setTimeout>>>({});
  const onConnected = useRef(options.onConnected);
  onConnected.current = options.onConnected;

  useEffect(
    () => () => {
      for (const timer of Object.values(timers.current)) clearTimeout(timer);
    },
    [],
  );

  const finish = useCallback(() => router.dismissTo(routes.overview), []);

  const clearError = useCallback((mode: ConnectMode) => {
    if (blocked.current[mode]) return;
    setErrors((current) => (current[mode] ? { ...current, [mode]: undefined } : current));
  }, []);

  const wait = useCallback((mode: ConnectMode, seconds: number) => {
    blocked.current[mode] = true;
    setWaiting((current) => ({ ...current, [mode]: true }));
    clearTimeout(timers.current[mode]);
    timers.current[mode] = setTimeout(
      () => {
        blocked.current[mode] = false;
        delete timers.current[mode];
        setWaiting((current) => ({ ...current, [mode]: false }));
      },
      Math.min(seconds, MAX_WAIT_SECONDS) * 1000,
    );
  }, []);

  const run = useCallback(
    async (mode: ConnectMode, action: () => Promise<ConnectResult>): Promise<unknown> => {
      if (running.current || blocked.current[mode]) return null;
      running.current = true;
      setBusy(true);
      setErrors((current) => ({ ...current, [mode]: undefined }));
      try {
        const result = await action();
        if (onConnected.current) onConnected.current(result);
        else if (result.revoke.outcome === 'failed') setRevokeFailed(true);
        else finish();
        return null;
      } catch (err) {
        setErrors((current) => ({ ...current, [mode]: { key: connectErrorKey(err, mode), params: apiErrorParams(err) } }));
        const seconds = isApiError(err) && err.status === 429 ? (err.retryAfter ?? 0) : 0;
        if (seconds > 0) wait(mode, seconds);
        return err;
      } finally {
        running.current = false;
        setBusy(false);
      }
    },
    [finish, wait],
  );

  return {
    busy,
    errorFor: (mode) => errors[mode] ?? null,
    isWaiting: (mode) => waiting[mode] === true,
    revokeFailed,
    run,
    finish,
    clearError,
  };
}
