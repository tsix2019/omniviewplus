import type { HubRecord, HubsState } from '@/stores/hubs';
import { usePrefs } from '@/stores/prefs';
import { resetStores, widgetToken } from '@/test/fixtures';

import { widgetLabels } from '../labels';
import {
  createSnapshotMemory,
  defaultRefreshDeps,
  refreshWidgets,
  rerenderWidgets,
  widgetHub,
  type RefreshDeps,
} from '../refresh';
import type { MobileSummary, SummaryResult } from '../summary';
import { createRefreshThrottle } from '../throttle';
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
  devices: [
    { id: 1, name: 'nas', online: true, status: 'online', cpu: 1, mem: 2, disk_max: 3 },
    { id: 2, name: 'pi', online: true, status: 'online', cpu: 4, mem: 5, disk_max: 6 },
  ],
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
    deviceIds: jest.fn((): readonly number[] => [1, 2]),
    tokens: jest.fn(async () => ({ token: 'ovp_mob_x', widgetToken: WGT })),
    summary: jest.fn(async () => result),
    labels: () => widgetLabels((key) => key),
    ongoingAllowed: () => true,
    memory: createSnapshotMemory(),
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
    expect(deps.summary).toHaveBeenCalledWith('https://h1.example.com', WGT, [1, 2]);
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

describe('refreshWidgets and the stores', () => {
  beforeEach(resetStores);
  afterEach(() => jest.restoreAllMocks());

  it('waits until the stores are loaded before reading anything (review I2)', async () => {
    let loaded = false;
    let markLoaded: () => void = () => undefined;
    const ready = new Promise<void>((resolve) => (markLoaded = resolve));
    // Before loading, hide-details reads as on, as the default deps do.
    let privacy: 'full' | 'generic' = 'full';
    const { deps, widgets } = setup(
      { kind: 'ok', summary: SUMMARY },
      { ready: () => ready, hideDetails: () => !loaded || privacy === 'generic' },
    );
    const pending = refreshWidgets(deps);
    await new Promise((resolve) => setImmediate(resolve));
    expect(deps.tokens).not.toHaveBeenCalled();
    expect(widgets.alert.updateSnapshot).not.toHaveBeenCalled();
    privacy = 'generic';
    loaded = true;
    markLoaded();
    await expect(pending).resolves.toBe('ok');
    expect(lastSnapshot(widgets.alert)).toMatchObject({ title: 'widget.detailsHidden' });
    expect(JSON.stringify(jest.mocked(widgets.alert.updateSnapshot).mock.calls)).not.toContain('disk full');
  });

  it('hides details by default until the preferences are loaded', async () => {
    usePrefs.setState({ pushPrivacy: 'full' });
    jest.spyOn(usePrefs.persist, 'hasHydrated').mockReturnValue(false);
    expect(defaultRefreshDeps().hideDetails?.()).toBe(true);
    jest.mocked(usePrefs.persist.hasHydrated).mockReturnValue(true);
    expect(defaultRefreshDeps().hideDetails?.()).toBe(false);
    usePrefs.setState({ pushPrivacy: 'generic' });
    expect(defaultRefreshDeps().hideDetails?.()).toBe(true);
  });

  it('reads the privacy setting when it renders, not when the request started', async () => {
    let hide = false;
    let answer: (r: SummaryResult) => void = () => undefined;
    const { deps, widgets, ongoing } = setup(
      { kind: 'ok', summary: SUMMARY },
      {
        hideDetails: () => hide,
        summary: jest.fn(() => new Promise<SummaryResult>((resolve) => (answer = resolve))),
      },
    );
    const pending = refreshWidgets(deps);
    await new Promise((resolve) => setImmediate(resolve));
    hide = true;
    answer({ kind: 'ok', summary: SUMMARY });
    await pending;
    expect(lastSnapshot(widgets.alert)).toMatchObject({ title: 'widget.detailsHidden' });
    expect(ongoing.show).toHaveBeenCalledWith(expect.objectContaining({ title: 'widget.criticalFiring' }));
  });

  it('is throttled when the deps carry a throttle', async () => {
    let now = 1_000_000;
    const timers: (() => void)[] = [];
    const throttle = createRefreshThrottle({
      minIntervalMs: 30_000,
      now: () => now,
      schedule: (fn) => void timers.push(fn),
    });
    const { deps } = setup({ kind: 'ok', summary: SUMMARY }, { throttle });
    await expect(refreshWidgets(deps)).resolves.toBe('ok');
    await expect(refreshWidgets(deps)).resolves.toBe('throttled');
    await expect(refreshWidgets(deps, { force: true })).resolves.toBe('ok');
    expect(deps.summary).toHaveBeenCalledTimes(2);
    now += 30_000;
    timers.splice(0).forEach((fn) => fn());
    await new Promise((resolve) => setImmediate(resolve));
    expect(deps.summary).toHaveBeenCalledTimes(3);
  });

  it('ends an ongoing alert that started for a hub that is no longer shown (review M8)', async () => {
    let state: HubState = { hubs: [hub('h1')], activeHubId: 'h1' };
    let shown: () => void = () => undefined;
    const ongoing: OngoingAlert = {
      show: jest.fn(() => new Promise<void>((resolve) => (shown = resolve))),
      endAll: jest.fn(async () => undefined),
    };
    const { deps } = setup({ kind: 'ok', summary: SUMMARY }, { hubState: () => state, ongoing });
    const pending = refreshWidgets(deps);
    await new Promise((resolve) => setImmediate(resolve));
    expect(ongoing.show).toHaveBeenCalled();
    state = { hubs: [], activeHubId: null };
    shown();
    await pending;
    expect(ongoing.endAll).toHaveBeenCalled();
  });
});

describe('rerenderWidgets (review I3)', () => {
  async function shownOnce(over: Partial<RefreshDeps> = {}) {
    const ctx = setup({ kind: 'ok', summary: SUMMARY }, over);
    await refreshWidgets(ctx.deps);
    jest.mocked(ctx.widgets.status.updateSnapshot).mockClear();
    jest.mocked(ctx.widgets.devices.updateSnapshot).mockClear();
    jest.mocked(ctx.widgets.alert.updateSnapshot).mockClear();
    jest.mocked(ctx.ongoing.show).mockClear();
    jest.mocked(ctx.ongoing.endAll).mockClear();
    jest.mocked(ctx.deps.summary).mockClear();
    return ctx;
  }

  it('hides details at once from the last summary, without the network', async () => {
    let hide = false;
    const { deps, widgets, ongoing } = await shownOnce({ hideDetails: () => hide });
    hide = true;
    await rerenderWidgets(deps);
    expect(deps.summary).not.toHaveBeenCalled();
    expect(lastSnapshot(widgets.alert)).toMatchObject({ state: 'ok', title: 'widget.detailsHidden', firing: 1 });
    expect(lastSnapshot(widgets.status)).toMatchObject({ state: 'ok', online: 2 });
    expect(ongoing.show).toHaveBeenCalledWith(
      expect.objectContaining({ title: 'widget.criticalFiring', body: 'widget.detailsHidden' }),
    );
    expect(JSON.stringify(jest.mocked(ongoing.show).mock.calls)).not.toContain('disk full');
  });

  it('wipes the alert title when there is no summary in memory to redraw', async () => {
    const { deps, widgets, ongoing } = setup({ kind: 'error' }, { hideDetails: () => true });
    await rerenderWidgets(deps);
    expect(lastSnapshot(widgets.alert)).toMatchObject({ state: 'loading', title: '' });
    expect(ongoing.endAll).toHaveBeenCalled();
    expect(deps.summary).not.toHaveBeenCalled();
  });

  it('leaves the widgets alone without a summary in memory when nothing needs hiding', async () => {
    const { deps, widgets, ongoing } = setup({ kind: 'error' });
    await rerenderWidgets(deps);
    expect(widgets.status.updateSnapshot).not.toHaveBeenCalled();
    expect(ongoing.endAll).not.toHaveBeenCalled();
  });

  it('ends the ongoing alert when it is switched off', async () => {
    let allowed = true;
    const { deps, ongoing } = await shownOnce({ ongoingAllowed: () => allowed });
    allowed = false;
    await rerenderWidgets(deps);
    expect(ongoing.endAll).toHaveBeenCalled();
    expect(ongoing.show).not.toHaveBeenCalled();
  });

  it('ends the ongoing alert without a summary in memory when it is switched off', async () => {
    const { deps, ongoing } = setup({ kind: 'error' }, { ongoingAllowed: () => false });
    await rerenderWidgets(deps);
    expect(ongoing.endAll).toHaveBeenCalled();
  });

  it('redraws in the new language and with the new device choice', async () => {
    let language = 'en';
    let ids: readonly number[] = [1, 2];
    const { deps, widgets } = await shownOnce({
      labels: () => widgetLabels((key) => `${language}:${key}`),
      deviceIds: jest.fn(() => ids),
    });
    language = 'zh';
    ids = [2];
    await rerenderWidgets(deps);
    expect(lastSnapshot(widgets.status)).toMatchObject({ onlineLabel: 'zh:widget.online' });
    expect(lastSnapshot(widgets.devices)).toMatchObject({ devices: [expect.objectContaining({ name: 'pi' })] });
  });

  it('does not reuse the summary of another session', async () => {
    let state: HubState = { hubs: [hub('h1')], activeHubId: 'h1' };
    const { deps, widgets } = await shownOnce({ hubState: () => state, hideDetails: () => false });
    state = { hubs: [{ ...hub('h1'), user: { id: 2, username: 'v', role: 'viewer' } }], activeHubId: 'h1' };
    await rerenderWidgets(deps);
    expect(widgets.status.updateSnapshot).not.toHaveBeenCalled();
  });

  it('redraws the sign-in and add-a-server messages in the new language', async () => {
    const signedOut = setup({ kind: 'error' }, { hubState: () => ({ hubs: [hub('h1', true)], activeHubId: 'h1' }) });
    await rerenderWidgets(signedOut.deps);
    expect(lastSnapshot(signedOut.widgets.status)).toMatchObject({ state: 'signedOut' });
    const none = setup({ kind: 'error' }, { hubState: () => ({ hubs: [], activeHubId: null }) });
    await rerenderWidgets(none.deps);
    expect(lastSnapshot(none.widgets.status)).toMatchObject({ state: 'noHub' });
  });
});
