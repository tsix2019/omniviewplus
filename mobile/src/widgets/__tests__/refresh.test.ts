import type { HubRecord, HubsState } from '@/stores/hubs';
import { widgetToken } from '@/test/fixtures';

import { widgetLabels } from '../labels';
import {
  createRefreshThrottle,
  refreshWidgets,
  watchWidgetHub,
  widgetHub,
  type RefreshDeps,
  type RefreshOutcome,
  type WatchDeps,
} from '../refresh';
import type { MobileSummary, SummaryResult } from '../summary';
import type { OngoingAlert, WidgetSet } from '../types';

const INSTANCE = 'a'.repeat(32);
const WGT = widgetToken('x');

function hub(id: string, signedOut = false): HubRecord {
  return {
    id,
    baseUrl: `https://${id}.example.com`,
    name: `Hub ${id}`,
    instanceId: INSTANCE,
    version: null,
    user: { id: 1, username: 'u', role: 'viewer' },
    addedAt: 0,
    signedOut,
  };
}

const SUMMARY: MobileSummary = {
  at: 1,
  hub_name: 'x',
  counts: { online: 2, offline: 0, firing: 1, probes_down: 0 },
  devices: [{ id: 1, name: 'nas', online: true, cpu: 1, mem: 2, disk_max: 3 }],
  top_alert: { id: 9, severity: 'critical', title: 'disk full', fired_at: 100 },
};

type HubState = Pick<HubsState, 'hubs' | 'activeHubId'>;

function setup(result: SummaryResult, over: Partial<RefreshDeps> = {}) {
  const widgets: WidgetSet = {
    status: { updateSnapshot: jest.fn() },
    devices: { updateSnapshot: jest.fn() },
    alert: { updateSnapshot: jest.fn() },
  };
  const ongoing: OngoingAlert = { show: jest.fn(async () => undefined), endAll: jest.fn(async () => undefined) };
  const deps: RefreshDeps = {
    widgets,
    ongoing,
    hubState: () => ({ hubs: [hub('h1')], activeHubId: 'h1' }),
    deviceIds: jest.fn(() => [1]),
    tokens: jest.fn(async () => ({ token: 'ovp_mob_x', widgetToken: WGT })),
    summary: jest.fn(async () => result),
    labels: () => widgetLabels((key) => key),
    ongoingAllowed: () => true,
    ...over,
  };
  return { deps, widgets, ongoing };
}

function lastSnapshot(handle: { updateSnapshot: unknown }): Record<string, unknown> {
  const calls = jest.mocked(handle.updateSnapshot as jest.Mock).mock.calls;
  return calls[calls.length - 1][0] as Record<string, unknown>;
}

describe('widgetHub', () => {
  it('shows the active hub, else the first signed-in hub', () => {
    expect(widgetHub({ hubs: [hub('h1', true), hub('h2'), hub('h3')], activeHubId: 'h3' })?.id).toBe('h3');
    expect(widgetHub({ hubs: [hub('h1', true), hub('h2')], activeHubId: 'gone' })?.id).toBe('h2');
    expect(widgetHub({ hubs: [hub('h1', true), hub('h2')], activeHubId: null })?.id).toBe('h2');
    expect(widgetHub({ hubs: [], activeHubId: null })).toBeNull();
  });

  it('keeps a signed-out active hub so the widgets can ask to sign in again', () => {
    expect(widgetHub({ hubs: [hub('h1', true), hub('h2')], activeHubId: 'h1' })?.id).toBe('h1');
  });
});

describe('refreshWidgets', () => {
  it('skips when the platform has no widgets', async () => {
    const { deps } = setup({ kind: 'ok', summary: SUMMARY }, { widgets: null });
    await expect(refreshWidgets(deps)).resolves.toBe('skipped');
    expect(deps.summary).not.toHaveBeenCalled();
  });

  it('updates all widgets with the widget token and shows the critical alert', async () => {
    const { deps, widgets, ongoing } = setup({ kind: 'ok', summary: SUMMARY });
    await expect(refreshWidgets(deps)).resolves.toBe('ok');
    expect(deps.deviceIds).toHaveBeenCalledWith('h1');
    expect(deps.summary).toHaveBeenCalledWith('https://h1.example.com', WGT, [1]);
    expect(widgets.status.updateSnapshot).toHaveBeenCalledWith(
      expect.objectContaining({ state: 'ok', online: 2, hubName: 'Hub h1' }),
    );
    expect(widgets.devices.updateSnapshot).toHaveBeenCalledWith(expect.objectContaining({ state: 'ok' }));
    expect(widgets.alert.updateSnapshot).toHaveBeenCalledWith(expect.objectContaining({ title: 'disk full' }));
    expect(ongoing.show).toHaveBeenCalledWith({
      key: 'h1:9',
      hubInstanceId: INSTANCE,
      alertId: 9,
      url: `ovp://open-alert?hub=${INSTANCE}&alert=9`,
      title: 'disk full',
      body: 'push.ongoingBody',
      props: { hubName: 'Hub h1', title: 'disk full', severityLabel: 'severity.critical', firedAt: 100 },
    });
  });

  it('never hands a token to the widgets', async () => {
    const { deps, widgets } = setup({ kind: 'ok', summary: SUMMARY });
    await refreshWidgets(deps);
    const written = JSON.stringify([
      jest.mocked(widgets.status.updateSnapshot).mock.calls,
      jest.mocked(widgets.devices.updateSnapshot).mock.calls,
      jest.mocked(widgets.alert.updateSnapshot).mock.calls,
    ]);
    expect(written).not.toMatch(/ovp_(mob|wgt)_|example\.com/);
  });

  it('ends the ongoing alert when nothing critical fires or it is not allowed', async () => {
    const calm = setup({
      kind: 'ok',
      summary: { ...SUMMARY, top_alert: { ...SUMMARY.top_alert!, severity: 'warning' } },
    });
    await refreshWidgets(calm.deps);
    expect(calm.ongoing.endAll).toHaveBeenCalled();
    expect(calm.ongoing.show).not.toHaveBeenCalled();

    const off = setup({ kind: 'ok', summary: SUMMARY }, { ongoingAllowed: () => false });
    await refreshWidgets(off.deps);
    expect(off.ongoing.show).not.toHaveBeenCalled();
    expect(off.ongoing.endAll).toHaveBeenCalled();
  });

  it('hides the alert title in the widgets and the ongoing alert when details are hidden', async () => {
    const { deps, widgets, ongoing } = setup({ kind: 'ok', summary: SUMMARY }, { hideDetails: () => true });
    await refreshWidgets(deps);
    expect(lastSnapshot(widgets.alert)).toMatchObject({ title: 'widget.detailsHidden', severity: 'critical' });
    expect(ongoing.show).toHaveBeenCalledWith(
      expect.objectContaining({
        title: 'widget.criticalFiring',
        body: 'widget.detailsHidden',
        props: { hubName: '', title: 'widget.criticalFiring', severityLabel: 'severity.critical', firedAt: 100 },
      }),
    );
    expect(JSON.stringify(jest.mocked(ongoing.show).mock.calls)).not.toContain('disk full');
  });

  it('asks to sign in again after a 401 or without tokens', async () => {
    const revoked = setup({ kind: 'unauthorized' });
    await expect(refreshWidgets(revoked.deps)).resolves.toBe('signedOut');
    expect(revoked.widgets.status.updateSnapshot).toHaveBeenCalledWith(
      expect.objectContaining({ state: 'signedOut', message: 'widget.signedOut' }),
    );
    expect(revoked.ongoing.endAll).toHaveBeenCalled();

    const noTokens = setup({ kind: 'ok', summary: SUMMARY }, { tokens: jest.fn(async () => null) });
    await expect(refreshWidgets(noTokens.deps)).resolves.toBe('signedOut');
    expect(noTokens.deps.summary).not.toHaveBeenCalled();

    const signedOut = setup({ kind: 'ok', summary: SUMMARY }, { hubState: () => ({ hubs: [hub('h1', true)], activeHubId: 'h1' }) });
    await expect(refreshWidgets(signedOut.deps)).resolves.toBe('signedOut');
    expect(signedOut.deps.tokens).not.toHaveBeenCalled();
    expect(lastSnapshot(signedOut.widgets.status)).toMatchObject({ state: 'signedOut', online: 0, updated: '' });
  });

  it('keeps the last snapshot on network errors', async () => {
    const { deps, widgets } = setup({ kind: 'error' });
    await expect(refreshWidgets(deps)).resolves.toBe('error');
    expect(widgets.status.updateSnapshot).not.toHaveBeenCalled();
  });

  it('asks to add a server when there is none', async () => {
    const { deps, widgets } = setup({ kind: 'ok', summary: SUMMARY }, { hubState: () => ({ hubs: [], activeHubId: null }) });
    await expect(refreshWidgets(deps)).resolves.toBe('noHub');
    expect(widgets.alert.updateSnapshot).toHaveBeenCalledWith(
      expect.objectContaining({ state: 'noHub', message: 'widget.noHub' }),
    );
  });

  it('drops a summary when the shown hub changed while it was loading', async () => {
    let state: HubState = { hubs: [hub('h1')], activeHubId: 'h1' };
    let answer: (r: SummaryResult) => void = () => undefined;
    const { deps, widgets, ongoing } = setup(
      { kind: 'ok', summary: SUMMARY },
      {
        hubState: () => state,
        summary: jest.fn(() => new Promise<SummaryResult>((resolve) => (answer = resolve))),
      },
    );
    const pending = refreshWidgets(deps);
    await Promise.resolve();
    await Promise.resolve();
    state = { hubs: [], activeHubId: null };
    answer({ kind: 'ok', summary: SUMMARY });
    await expect(pending).resolves.toBe('superseded');
    expect(widgets.status.updateSnapshot).not.toHaveBeenCalled();
    expect(ongoing.show).not.toHaveBeenCalled();
  });
});

describe('createRefreshThrottle', () => {
  function clock() {
    let now = 1_000_000;
    const timers: { at: number; fn: () => void; cancelled: boolean }[] = [];
    return {
      now: () => now,
      schedule: (fn: () => void, ms: number) => {
        const t = { at: now + ms, fn, cancelled: false };
        timers.push(t);
        return () => {
          t.cancelled = true;
        };
      },
      advance(ms: number) {
        now += ms;
        for (const t of timers.splice(0)) {
          if (t.cancelled) continue;
          if (t.at <= now) t.fn();
          else timers.push(t);
        }
      },
      pending: () => timers.filter((t) => !t.cancelled).length,
    };
  }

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
    let finishFirst: () => void = () => undefined;
    const first = jest.fn(
      () =>
        new Promise<RefreshOutcome>((resolve) => {
          order.push('first:start');
          finishFirst = () => {
            order.push('first:end');
            resolve('ok');
          };
        }),
    );
    const second = jest.fn(async (): Promise<RefreshOutcome> => {
      order.push('second');
      return 'ok';
    });
    const a1 = throttle.run('a', false, first, jest.fn());
    const a2 = throttle.run('a', false, first, jest.fn());
    const b = throttle.run('b', false, second, jest.fn());
    await Promise.resolve();
    finishFirst();
    await expect(a1).resolves.toBe('ok');
    await expect(a2).resolves.toBe('ok');
    await expect(b).resolves.toBe('ok');
    expect(first).toHaveBeenCalledTimes(1);
    expect(order).toEqual(['first:start', 'first:end', 'second']);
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

  it('is used by refreshWidgets when the deps carry one', async () => {
    const c = clock();
    const throttle = createRefreshThrottle({ minIntervalMs: 30_000, now: c.now, schedule: c.schedule });
    const { deps } = setup({ kind: 'ok', summary: SUMMARY }, { throttle });
    await expect(refreshWidgets(deps)).resolves.toBe('ok');
    await expect(refreshWidgets(deps)).resolves.toBe('throttled');
    await expect(refreshWidgets(deps, { force: true })).resolves.toBe('ok');
    expect(deps.summary).toHaveBeenCalledTimes(2);
    c.advance(30_000);
    await new Promise((resolve) => setImmediate(resolve));
    expect(deps.summary).toHaveBeenCalledTimes(3);
  });
});

describe('watchWidgetHub', () => {
  function watch(initial: HubState, result: SummaryResult = { kind: 'error' }) {
    let state = initial;
    let listener: ((next: HubState, previous: HubState) => void) | null = null;
    const { deps, widgets, ongoing } = setup(result, { hubState: () => state });
    const watchDeps: WatchDeps = {
      refresh: deps,
      forgetDevices: jest.fn(),
      subscribe: (l) => {
        listener = l;
        return () => {
          listener = null;
        };
      },
    };
    const stop = watchWidgetHub(watchDeps);
    const change = async (next: HubState) => {
      const previous = state;
      state = next;
      listener?.(next, previous);
      await new Promise((resolve) => setImmediate(resolve));
    };
    return { change, stop, widgets, ongoing, watchDeps, deps };
  }

  it('wipes the widgets at once when the shown hub is removed', async () => {
    const w = watch({ hubs: [hub('h1')], activeHubId: 'h1' });
    await w.change({ hubs: [], activeHubId: null });
    expect(lastSnapshot(w.widgets.status)).toMatchObject({ state: 'noHub', online: 0, hubName: '' });
    expect(lastSnapshot(w.widgets.alert)).toMatchObject({ state: 'noHub', title: '' });
    expect(w.ongoing.endAll).toHaveBeenCalled();
    expect(w.watchDeps.forgetDevices).toHaveBeenCalledWith('h1');
  });

  it('wipes the widgets when the shown hub is signed out', async () => {
    const w = watch({ hubs: [hub('h1')], activeHubId: 'h1' });
    await w.change({ hubs: [hub('h1', true)], activeHubId: 'h1' });
    expect(lastSnapshot(w.widgets.devices)).toMatchObject({ state: 'signedOut', devices: [] });
    expect(w.ongoing.endAll).toHaveBeenCalled();
    expect(w.watchDeps.forgetDevices).not.toHaveBeenCalled();
  });

  it('wipes the widgets and the device choice when another user signs in to the hub', async () => {
    const w = watch({ hubs: [hub('h1')], activeHubId: 'h1' });
    const other = { ...hub('h1'), user: { id: 2, username: 'v', role: 'viewer' as const } };
    await w.change({ hubs: [other], activeHubId: 'h1' });
    // The new session's summary failed (error), so the placeholder stays.
    expect(lastSnapshot(w.widgets.status)).toMatchObject({ state: 'loading', online: 0 });
    expect(w.watchDeps.forgetDevices).toHaveBeenCalledWith('h1');
    expect(w.deps.summary).toHaveBeenCalled();
  });

  it('forgets the device choice of a reinstalled hub', async () => {
    const w = watch({ hubs: [hub('h1'), hub('h2')], activeHubId: 'h1' });
    await w.change({ hubs: [hub('h1'), { ...hub('h2'), instanceId: 'b'.repeat(32) }], activeHubId: 'h1' });
    expect(w.watchDeps.forgetDevices).toHaveBeenCalledWith('h2');
    // h2 is not shown, so the widgets keep their data.
    expect(w.widgets.status.updateSnapshot).not.toHaveBeenCalled();
  });

  it('leaves the widgets alone for unrelated changes and stops when asked', async () => {
    const w = watch({ hubs: [hub('h1')], activeHubId: 'h1' });
    await w.change({ hubs: [{ ...hub('h1'), version: '0.6.0' }], activeHubId: 'h1' });
    expect(w.widgets.status.updateSnapshot).not.toHaveBeenCalled();
    w.stop();
    await w.change({ hubs: [], activeHubId: null });
    expect(w.widgets.status.updateSnapshot).not.toHaveBeenCalled();
  });
});
