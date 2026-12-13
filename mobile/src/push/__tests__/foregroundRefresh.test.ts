import { QueryClient, QueryObserver } from '@tanstack/react-query';

import { hubQueryKey } from '@/api/query';
import { keys } from '@/data/keys';

import { createPushRefresher, PUSH_REFRESH_WINDOW_MS } from '../foregroundRefresh';

/**
 * A client with active observers on the queries one hub's screens keep open
 * (NativeTabs keep visited tabs mounted), each counting its requests.
 */
function hubScreens(hubId: string) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: Infinity, staleTime: Infinity } } });
  const requests: Record<string, number> = {};
  const unsubscribe: (() => void)[] = [];
  const watch = (name: string, parts: readonly unknown[]) => {
    requests[name] = 0;
    const observer = new QueryObserver(client, {
      queryKey: hubQueryKey(hubId, ...parts),
      queryFn: async () => {
        requests[name] = (requests[name] ?? 0) + 1;
        return name;
      },
    });
    unsubscribe.push(observer.subscribe(() => undefined));
  };
  watch('overview', keys.overview());
  watch('firing', keys.alertsFiring());
  watch('history', keys.alertsHistory());
  watch('attention', keys.attention());
  watch('me', keys.me());
  watch('alert9', keys.alert(9));
  watch('alert10', keys.alert(10));
  watch('device', keys.device(4));
  watch('metrics', keys.metrics(4, 'cpu', '1h'));
  return {
    client,
    requests,
    reset: () => {
      for (const name of Object.keys(requests)) requests[name] = 0;
    },
    close: () => {
      for (const stop of unsubscribe) stop();
      client.clear();
    },
  };
}

describe('createPushRefresher (final review I1)', () => {
  beforeEach(() => {
    jest.useFakeTimers();
  });
  afterEach(() => {
    jest.useRealTimers();
  });

  it('turns a burst of pushes into one round of the queries a push concerns', async () => {
    const screens = hubScreens('h1');
    await jest.advanceTimersByTimeAsync(0);
    screens.reset();
    const onFlush = jest.fn();
    const refresher = createPushRefresher(screens.client, onFlush);

    for (let i = 0; i < 10; i++) {
      refresher.note('h1', i % 2 === 0 ? 9 : null);
      await jest.advanceTimersByTimeAsync(100);
    }
    // Nothing is asked while the window is open.
    expect(Object.values(screens.requests).every((n) => n === 0)).toBe(true);
    await jest.advanceTimersByTimeAsync(PUSH_REFRESH_WINDOW_MS);

    expect(screens.requests).toEqual({
      overview: 1,
      firing: 1,
      attention: 1,
      alert9: 1,
      // Not touched by these pushes: the loaded history pages, the user, other
      // alerts and an open device screen.
      history: 0,
      me: 0,
      alert10: 0,
      device: 0,
      metrics: 0,
    });
    expect(onFlush).toHaveBeenCalledTimes(1);
    refresher.dispose();
    screens.close();
  });

  it('keeps a long storm to one round per window', async () => {
    const screens = hubScreens('h1');
    await jest.advanceTimersByTimeAsync(0);
    screens.reset();
    const refresher = createPushRefresher(screens.client, () => undefined);
    // 100 pushes over 10 s.
    for (let i = 0; i < 100; i++) {
      refresher.note('h1', 9);
      await jest.advanceTimersByTimeAsync(100);
    }
    await jest.advanceTimersByTimeAsync(PUSH_REFRESH_WINDOW_MS);
    const rounds = Math.ceil(10_000 / PUSH_REFRESH_WINDOW_MS) + 1;
    expect(screens.requests.overview).toBeLessThanOrEqual(rounds);
    expect(screens.requests.firing).toBeLessThanOrEqual(rounds);
    expect(screens.requests.alert9).toBeLessThanOrEqual(rounds);
    expect(screens.requests.history).toBe(0);
    refresher.dispose();
    screens.close();
  });

  it('never restarts a request already under way', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: Infinity } } });
    let started = 0;
    let aborted = 0;
    const observer = new QueryObserver(client, {
      queryKey: hubQueryKey('h1', ...keys.overview()),
      queryFn: ({ signal }) => {
        started++;
        signal.addEventListener('abort', () => {
          aborted++;
        });
        return new Promise((resolve) => setTimeout(() => resolve('ok'), 5_000));
      },
    });
    const stop = observer.subscribe(() => undefined);
    await jest.advanceTimersByTimeAsync(0);
    expect(started).toBe(1);
    const refresher = createPushRefresher(client, () => undefined);
    refresher.note('h1', null);
    await jest.advanceTimersByTimeAsync(PUSH_REFRESH_WINDOW_MS);
    expect(started).toBe(1);
    expect(aborted).toBe(0);
    await jest.advanceTimersByTimeAsync(5_000);
    refresher.dispose();
    stop();
    client.clear();
  });

  it('keeps hubs apart: each hub gets its own window and only its own queries', async () => {
    const one = hubScreens('h1');
    await jest.advanceTimersByTimeAsync(0);
    const invalidate = jest.spyOn(one.client, 'invalidateQueries');
    const refresher = createPushRefresher(one.client, () => undefined);
    refresher.note('h1', 9);
    refresher.note('h2', 10);
    await jest.advanceTimersByTimeAsync(PUSH_REFRESH_WINDOW_MS);
    const hubsAsked = new Set(invalidate.mock.calls.map((c) => (c[0]?.queryKey as unknown[])[1]));
    expect(hubsAsked).toEqual(new Set(['h1', 'h2']));
    for (const [filters, options] of invalidate.mock.calls) {
      expect(options).toEqual({ cancelRefetch: false });
      const key = filters?.queryKey as unknown[];
      expect(key[0]).toBe('hub');
      expect(['overview', 'attention', 'alerts', 'alert']).toContain(key[2]);
      if (key[1] === 'h1' && key[2] === 'alert') expect(key[3]).toBe(9);
      if (key[1] === 'h2' && key[2] === 'alert') expect(key[3]).toBe(10);
    }
    refresher.dispose();
    one.close();
  });

  it('leaves no timer behind once disposed', async () => {
    const client = new QueryClient();
    const onFlush = jest.fn();
    const refresher = createPushRefresher(client, onFlush);
    refresher.note('h1', 9);
    refresher.dispose();
    expect(jest.getTimerCount()).toBe(0);
    await jest.advanceTimersByTimeAsync(PUSH_REFRESH_WINDOW_MS);
    expect(onFlush).not.toHaveBeenCalled();
    client.clear();
  });
});
