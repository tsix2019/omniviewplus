import { createRefreshThrottle, type RefreshOutcome } from '../throttle';

function clock() {
  let now = 1_000_000;
  const timers: { at: number; fn: () => void }[] = [];
  return {
    now: () => now,
    schedule: (fn: () => void, ms: number) => {
      timers.push({ at: now + ms, fn });
    },
    advance(ms: number) {
      now += ms;
      for (const t of timers.splice(0)) {
        if (t.at <= now) t.fn();
        else timers.push(t);
      }
    },
    pending: () => timers.length,
  };
}

function deferred() {
  let resolve: (o: RefreshOutcome) => void = () => undefined;
  const promise = new Promise<RefreshOutcome>((r) => (resolve = r));
  return { promise, resolve };
}

const tick = () => new Promise((resolve) => setImmediate(resolve));

describe('createRefreshThrottle', () => {
  it('runs the same refresh at most once per interval and catches up afterwards', async () => {
    const c = clock();
    const throttle = createRefreshThrottle({ minIntervalMs: 30_000, now: c.now, schedule: c.schedule });
    const task = jest.fn(async (): Promise<RefreshOutcome> => 'ok');
    const retry = jest.fn();
    await expect(throttle.run('k', false, task, retry)).resolves.toBe('ok');
    await expect(throttle.run('k', false, task, retry)).resolves.toBe('throttled');
    await expect(throttle.run('k', false, task, retry)).resolves.toBe('throttled');
    expect(task).toHaveBeenCalledTimes(1);
    expect(c.pending()).toBe(1);
    c.advance(29_999);
    expect(retry).not.toHaveBeenCalled();
    c.advance(1);
    expect(retry).toHaveBeenCalledTimes(1);
    await expect(throttle.run('k', false, task, retry)).resolves.toBe('ok');
    expect(task).toHaveBeenCalledTimes(2);
  });

  it('runs at once when what the widgets show changed, or when forced', async () => {
    const c = clock();
    const throttle = createRefreshThrottle({ minIntervalMs: 30_000, now: c.now, schedule: c.schedule });
    const task = jest.fn(async (): Promise<RefreshOutcome> => 'ok');
    await throttle.run('a', false, task, jest.fn());
    await expect(throttle.run('b', false, task, jest.fn())).resolves.toBe('ok');
    await expect(throttle.run('b', true, task, jest.fn())).resolves.toBe('ok');
    expect(task).toHaveBeenCalledTimes(3);
  });

  it('shares a running refresh and runs different ones one after another', async () => {
    const c = clock();
    const throttle = createRefreshThrottle({ minIntervalMs: 30_000, now: c.now, schedule: c.schedule });
    const order: string[] = [];
    const gate = deferred();
    const first = jest.fn(() => {
      order.push('first:start');
      return gate.promise.then((o) => {
        order.push('first:end');
        return o;
      });
    });
    const second = jest.fn(async (): Promise<RefreshOutcome> => {
      order.push('second');
      return 'ok';
    });
    const a1 = throttle.run('a', false, first, jest.fn());
    const a2 = throttle.run('a', false, first, jest.fn());
    const b = throttle.run('b', false, second, jest.fn());
    await tick();
    gate.resolve('ok');
    await expect(a1).resolves.toBe('ok');
    await expect(a2).resolves.toBe('ok');
    await expect(b).resolves.toBe('ok');
    expect(first).toHaveBeenCalledTimes(1);
    expect(order).toEqual(['first:start', 'first:end', 'second']);
  });

  it('runs a forced refresh again instead of joining one that started earlier (review M4)', async () => {
    const c = clock();
    const throttle = createRefreshThrottle({ minIntervalMs: 30_000, now: c.now, schedule: c.schedule });
    const gate = deferred();
    const old = jest.fn(() => gate.promise);
    const fresh = jest.fn(async (): Promise<RefreshOutcome> => 'ok');
    const before = throttle.run('a', false, old, jest.fn());
    const forced = throttle.run('a', true, fresh, jest.fn());
    await tick();
    expect(fresh).not.toHaveBeenCalled();
    gate.resolve('signedOut');
    await expect(before).resolves.toBe('signedOut');
    await expect(forced).resolves.toBe('ok');
    expect(fresh).toHaveBeenCalledTimes(1);
  });

  it('starts the interval when a queued refresh runs, not when it was asked for', async () => {
    const c = clock();
    const throttle = createRefreshThrottle({ minIntervalMs: 30_000, now: c.now, schedule: c.schedule });
    const gate = deferred();
    const slow = jest.fn(() => gate.promise);
    const task = jest.fn(async (): Promise<RefreshOutcome> => 'ok');
    void throttle.run('a', false, slow, jest.fn());
    const queued = throttle.run('b', false, task, jest.fn());
    c.advance(20_000);
    gate.resolve('ok');
    await queued;
    // "b" ran at +20 s, so +45 s is within its interval.
    c.advance(25_000);
    await expect(throttle.run('b', false, task, jest.fn())).resolves.toBe('throttled');
  });

  it('keeps going after a failed refresh', async () => {
    const c = clock();
    const throttle = createRefreshThrottle({ minIntervalMs: 30_000, now: c.now, schedule: c.schedule });
    const failing = jest.fn(async (): Promise<RefreshOutcome> => {
      throw new Error('boom');
    });
    await expect(throttle.run('a', false, failing, jest.fn())).resolves.toBe('error');
    await expect(throttle.run('b', false, async () => 'ok', jest.fn())).resolves.toBe('ok');
  });
});
