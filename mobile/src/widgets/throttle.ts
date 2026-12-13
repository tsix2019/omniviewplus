/**
 * "throttled": the same refresh ran less than the interval ago (a catch-up
 * refresh is scheduled). "superseded": the hub the widgets show changed
 * while the summary was loading, so the answer was dropped.
 */
export type RefreshOutcome = 'skipped' | 'ok' | 'signedOut' | 'noHub' | 'error' | 'throttled' | 'superseded';

export interface RefreshThrottle {
  /**
   * Runs `task` unless a refresh with the same key started less than the
   * interval ago; then it calls `retry` once the interval is over. A running
   * or queued refresh with the same key is shared unless `force` is set;
   * refreshes run one at a time. Never rejects (a failed task counts as "error").
   */
  run(key: string, force: boolean, task: () => Promise<RefreshOutcome>, retry: () => void): Promise<RefreshOutcome>;
}

export function createRefreshThrottle(options: {
  minIntervalMs: number;
  now?: () => number;
  schedule?: (fn: () => void, ms: number) => void;
}): RefreshThrottle {
  const now = options.now ?? Date.now;
  const schedule = options.schedule ?? ((fn: () => void, ms: number) => void setTimeout(fn, ms));
  // `last` is stamped when a refresh starts running, not when it is queued.
  let last: { key: string; at: number } | null = null;
  let pending: { key: string; promise: Promise<RefreshOutcome> } | null = null;
  let tail: Promise<unknown> = Promise.resolve();
  let retryPending = false;

  return {
    run(key, force, task, retry) {
      // A forced refresh never joins one that was asked for before the change
      // that forced it (review M4): it queues a new run.
      if (!force && pending && pending.key === key) return pending.promise;
      const at = now();
      const elapsed = last && last.key === key ? at - last.at : Infinity;
      // A clock set back counts as "long ago".
      if (!force && elapsed >= 0 && elapsed < options.minIntervalMs) {
        if (!retryPending) {
          retryPending = true;
          schedule(() => {
            retryPending = false;
            retry();
          }, options.minIntervalMs - elapsed);
        }
        return Promise.resolve('throttled');
      }
      const promise = tail
        .then(() => {
          last = { key, at: now() };
          return task();
        })
        .then(
          (outcome) => outcome,
          (): RefreshOutcome => 'error',
        );
      const entry = { key, promise };
      pending = entry;
      tail = promise;
      void promise.then(() => {
        if (pending === entry) pending = null;
      });
      return promise;
    },
  };
}
