import type { HubRecord, HubsState } from '@/stores/hubs';
import { widgetToken } from '@/test/fixtures';

import { widgetLabels } from '../labels';
import { createSnapshotMemory, refreshWidgets, type RefreshDeps } from '../refresh';
import type { MobileSummary, SummaryResult } from '../summary';
import type { OngoingAlert, WidgetSet } from '../types';
import { watchWidgets, type WatchDeps } from '../watch';

type HubState = Pick<HubsState, 'hubs' | 'activeHubId'>;

const INSTANCE = 'a'.repeat(32);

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
  devices: [{ id: 1, name: 'nas', online: true, status: 'online', cpu: 1, mem: 2, disk_max: 3 }],
  top_alert: { id: 9, severity: 'critical', title: 'disk full', fired_at: 100 },
};

const tick = () => new Promise((resolve) => setImmediate(resolve));

function lastSnapshot(handle: { updateSnapshot: unknown }): Record<string, unknown> {
  const calls = jest.mocked(handle.updateSnapshot as jest.Mock).mock.calls;
  return calls[calls.length - 1][0] as Record<string, unknown>;
}

function writes(widgets: WidgetSet): number {
  return (
    jest.mocked(widgets.status.updateSnapshot).mock.calls.length +
    jest.mocked(widgets.devices.updateSnapshot).mock.calls.length +
    jest.mocked(widgets.alert.updateSnapshot).mock.calls.length
  );
}

/**
 * A watcher over fake stores. `loaded` starts false, as at app start: the
 * hubs store first holds its defaults, then the stored list.
 */
function harness(stored: HubState, result: SummaryResult = { kind: 'error' }) {
  let state: HubState = { hubs: [], activeHubId: null };
  let hide = false;
  let language = 'en';
  const hubListeners = new Set<() => void>();
  const viewListeners = new Set<() => void>();
  let markReady: () => void = () => undefined;
  const ready = new Promise<void>((resolve) => (markReady = resolve));
  const widgets: WidgetSet = {
    status: { updateSnapshot: jest.fn() },
    devices: { updateSnapshot: jest.fn() },
    alert: { updateSnapshot: jest.fn() },
  };
  const ongoing: OngoingAlert = { show: jest.fn(async () => undefined), endAll: jest.fn(async () => undefined) };
  const refresh: RefreshDeps = {
    widgets,
    ongoing,
    hubState: () => state,
    deviceIds: () => [1],
    tokens: jest.fn(async () => ({ token: 'ovp_mob_x', widgetToken: widgetToken('x') })),
    summary: jest.fn(async () => result),
    labels: () => widgetLabels((key) => `${language}:${key}`),
    ongoingAllowed: () => true,
    hideDetails: () => hide,
    ready: () => ready,
    memory: createSnapshotMemory(),
  };
  const deps: WatchDeps = {
    refresh,
    forgetDevices: jest.fn(),
    ready: () => ready,
    subscribeHubs: (l) => {
      hubListeners.add(l);
      return () => hubListeners.delete(l);
    },
    subscribeView: (l) => {
      viewListeners.add(l);
      return () => viewListeners.delete(l);
    },
  };
  return {
    widgets,
    ongoing,
    refresh,
    deps,
    async load() {
      state = stored;
      hubListeners.forEach((l) => l());
      markReady();
      await tick();
    },
    async setHubs(next: HubState) {
      state = next;
      hubListeners.forEach((l) => l());
      await tick();
    },
    async setView(change: { hide?: boolean; language?: string }) {
      if (change.hide !== undefined) hide = change.hide;
      if (change.language !== undefined) language = change.language;
      viewListeners.forEach((l) => l());
      await tick();
    },
    reset() {
      for (const w of [widgets.status, widgets.devices, widgets.alert]) jest.mocked(w.updateSnapshot).mockClear();
      jest.mocked(ongoing.endAll).mockClear();
      jest.mocked(ongoing.show).mockClear();
      jest.mocked(refresh.summary).mockClear();
    },
  };
}

describe('watchWidgets', () => {
  it('does not take loading the stored hubs for a change of hub (review I1)', async () => {
    const h = harness({ hubs: [hub('h1')], activeHubId: 'h1' });
    watchWidgets(h.deps);
    await h.load();
    expect(writes(h.widgets)).toBe(0);
    expect(h.ongoing.endAll).not.toHaveBeenCalled();
    expect(h.deps.forgetDevices).not.toHaveBeenCalled();
    expect(h.refresh.summary).not.toHaveBeenCalled();
  });

  it('keeps the last good snapshot when the refresh after a start fails (review I1)', async () => {
    const h = harness({ hubs: [hub('h1')], activeHubId: 'h1' }, { kind: 'error' });
    watchWidgets(h.deps);
    await h.load();
    await expect(refreshWidgets(h.refresh)).resolves.toBe('error');
    expect(writes(h.widgets)).toBe(0);
    expect(h.ongoing.endAll).not.toHaveBeenCalled();
  });

  it('wipes the widgets at once when the shown hub is removed', async () => {
    const h = harness({ hubs: [hub('h1')], activeHubId: 'h1' });
    watchWidgets(h.deps);
    await h.load();
    await h.setHubs({ hubs: [], activeHubId: null });
    expect(lastSnapshot(h.widgets.status)).toMatchObject({ state: 'noHub', online: 0, hubName: '' });
    expect(lastSnapshot(h.widgets.alert)).toMatchObject({ state: 'noHub', title: '' });
    expect(h.ongoing.endAll).toHaveBeenCalled();
    expect(h.deps.forgetDevices).toHaveBeenCalledWith('h1');
  });

  it('wipes the widgets when the shown hub is signed out', async () => {
    const h = harness({ hubs: [hub('h1')], activeHubId: 'h1' });
    watchWidgets(h.deps);
    await h.load();
    await h.setHubs({ hubs: [hub('h1', true)], activeHubId: 'h1' });
    expect(lastSnapshot(h.widgets.devices)).toMatchObject({ state: 'signedOut', devices: [] });
    expect(h.ongoing.endAll).toHaveBeenCalled();
    expect(h.deps.forgetDevices).not.toHaveBeenCalled();
  });

  it('wipes the widgets and the device choice when another user signs in to the hub', async () => {
    const h = harness({ hubs: [hub('h1')], activeHubId: 'h1' });
    watchWidgets(h.deps);
    await h.load();
    const other = { ...hub('h1'), user: { id: 2, username: 'v', role: 'viewer' as const } };
    await h.setHubs({ hubs: [other], activeHubId: 'h1' });
    // The new session's summary failed (error), so the placeholder stays.
    expect(lastSnapshot(h.widgets.status)).toMatchObject({ state: 'loading', online: 0 });
    expect(h.deps.forgetDevices).toHaveBeenCalledWith('h1');
    expect(h.refresh.summary).toHaveBeenCalled();
  });

  it('forgets the device choice of a reinstalled hub that is not shown', async () => {
    const h = harness({ hubs: [hub('h1'), hub('h2')], activeHubId: 'h1' });
    watchWidgets(h.deps);
    await h.load();
    await h.setHubs({ hubs: [hub('h1'), { ...hub('h2'), instanceId: 'b'.repeat(32) }], activeHubId: 'h1' });
    expect(h.deps.forgetDevices).toHaveBeenCalledWith('h2');
    expect(writes(h.widgets)).toBe(0);
  });

  it('hides details at once, offline, when the user turns it on (review I3)', async () => {
    const h = harness({ hubs: [hub('h1')], activeHubId: 'h1' }, { kind: 'ok', summary: SUMMARY });
    watchWidgets(h.deps);
    await h.load();
    await refreshWidgets(h.refresh);
    expect(lastSnapshot(h.widgets.alert)).toMatchObject({ title: 'disk full' });
    h.reset();
    jest.mocked(h.refresh.summary).mockResolvedValue({ kind: 'error' });
    await h.setView({ hide: true });
    expect(lastSnapshot(h.widgets.alert)).toMatchObject({ state: 'ok', title: 'en:widget.detailsHidden' });
    expect(h.ongoing.show).toHaveBeenCalledWith(expect.objectContaining({ title: 'en:widget.criticalFiring' }));
    expect(JSON.stringify(jest.mocked(h.widgets.alert.updateSnapshot).mock.calls)).not.toContain('disk full');
  });

  it('redraws in the new language', async () => {
    const h = harness({ hubs: [hub('h1')], activeHubId: 'h1' }, { kind: 'ok', summary: SUMMARY });
    watchWidgets(h.deps);
    await h.load();
    await refreshWidgets(h.refresh);
    h.reset();
    await h.setView({ language: 'zh' });
    expect(lastSnapshot(h.widgets.status)).toMatchObject({ onlineLabel: 'zh:widget.online' });
  });

  it('ignores preference and hub changes before the stores are loaded, and stops when asked', async () => {
    const h = harness({ hubs: [hub('h1')], activeHubId: 'h1' });
    const stop = watchWidgets(h.deps);
    await h.setView({ hide: true });
    expect(writes(h.widgets)).toBe(0);
    await h.load();
    await h.setHubs({ hubs: [{ ...hub('h1'), version: '0.6.0' }], activeHubId: 'h1' });
    expect(writes(h.widgets)).toBe(0);
    stop();
    await h.setHubs({ hubs: [], activeHubId: null });
    await h.setView({ hide: false });
    expect(writes(h.widgets)).toBe(0);
  });

  it('never leaves a failed refresh unhandled (Task 10 review)', async () => {
    // refreshWidgets can reject when something outside its own try fails;
    // here the throttle throws. A hub change and a view change both refresh.
    const unhandled = jest.fn();
    process.on('unhandledRejection', unhandled);
    try {
      const h = harness({ hubs: [hub('h1')], activeHubId: 'h1' });
      h.refresh.throttle = {
        run: () => {
          throw new Error('throttle');
        },
      };
      watchWidgets(h.deps);
      await h.load();
      await h.setHubs({ hubs: [hub('h2')], activeHubId: 'h2' });
      await h.setView({ hide: true });
      await tick();
      expect(unhandled).not.toHaveBeenCalled();
    } finally {
      process.off('unhandledRejection', unhandled);
    }
  });
});
