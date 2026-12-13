import { createIosOngoing, widgetSet, type ActivityFactory, type ActivityInstance } from '../registry.ios';
import type { AlertActivityProps, OngoingAlertInfo } from '../types';

const PROPS: AlertActivityProps = { hubName: 'Home', title: 'disk full', severityLabel: 'Critical', firedAt: 100 };
const INFO: OngoingAlertInfo = {
  key: 'h1:9',
  hubInstanceId: 'a'.repeat(32),
  alertId: 9,
  url: 'ovp://open-alert?hub=aa&alert=9',
  title: 'disk full',
  body: 'Critical alert on Home',
  props: PROPS,
};
const OTHER: OngoingAlertInfo = {
  ...INFO,
  key: 'h1:10',
  alertId: 10,
  url: 'ovp://open-alert?hub=aa&alert=10',
  props: { ...PROPS, title: 'cpu hot', firedAt: 200 },
};

function instance() {
  return { update: jest.fn(async () => undefined), end: jest.fn(async () => undefined) };
}

/** A factory whose getInstances() reflects what start() and end() did, like ActivityKit. */
function liveFactory() {
  const running: ReturnType<typeof instance>[] = [];
  const factory = {
    start: jest.fn((_props: AlertActivityProps, _url?: string) => {
      const a = instance();
      a.end.mockImplementation(async () => {
        running.splice(running.indexOf(a), 1);
      });
      running.push(a);
      return a;
    }),
    getInstances: jest.fn(() => [...running]),
  };
  return { factory, running };
}

function deferred() {
  let resolve!: () => void;
  const promise = new Promise<void>((r) => {
    resolve = r;
  });
  return { promise, resolve };
}

describe('iOS registry', () => {
  it('exposes the three widgets', () => {
    expect(widgetSet).not.toBeNull();
    expect(widgetSet?.status.updateSnapshot).toEqual(expect.any(Function));
    expect(widgetSet?.devices.updateSnapshot).toEqual(expect.any(Function));
    expect(widgetSet?.alert.updateSnapshot).toEqual(expect.any(Function));
  });

  it('starts a Live Activity only in the foreground', async () => {
    const started = instance();
    const factory = { start: jest.fn(() => started), getInstances: jest.fn(() => [] as ReturnType<typeof instance>[]) };
    await createIosOngoing(factory, () => false).show(INFO);
    expect(factory.start).not.toHaveBeenCalled();
    await createIosOngoing(factory, () => true).show(INFO);
    expect(factory.start).toHaveBeenCalledWith(PROPS, INFO.url);
  });

  it('updates the running activity and ends extra ones', async () => {
    const a = instance();
    const b = instance();
    const factory = { start: jest.fn(), getInstances: jest.fn(() => [a, b]) };
    await createIosOngoing(factory, () => false).show(INFO);
    expect(a.update).toHaveBeenCalledWith(PROPS);
    expect(b.end).toHaveBeenCalledWith('immediate');
    expect(factory.start).not.toHaveBeenCalled();
  });

  it('ends every activity', async () => {
    const a = instance();
    const factory = { start: jest.fn(), getInstances: jest.fn(() => [a]) };
    await createIosOngoing(factory, () => true).endAll();
    expect(a.end).toHaveBeenCalledWith('immediate');
  });

  it('updates the same alert in place instead of starting a second activity', async () => {
    const { factory, running } = liveFactory();
    const ongoing = createIosOngoing(factory, () => true);
    await ongoing.show(INFO);
    const changed = { ...INFO, props: { ...PROPS, hubName: '', title: 'Critical alert' } };
    await ongoing.show(changed);
    await ongoing.show(changed);
    expect(factory.start).toHaveBeenCalledTimes(1);
    expect(running).toHaveLength(1);
    expect(running[0].update).toHaveBeenLastCalledWith(changed.props);
    expect(running[0].end).not.toHaveBeenCalled();
  });

  it('replaces the activity for another alert in the foreground, so a tap opens that alert', async () => {
    const { factory, running } = liveFactory();
    const ongoing = createIosOngoing(factory, () => true);
    await ongoing.show(INFO);
    const first = running[0];
    await ongoing.show(OTHER);
    expect(first.end).toHaveBeenCalledWith('immediate');
    expect(factory.start).toHaveBeenLastCalledWith(OTHER.props, OTHER.url);
    expect(running).toHaveLength(1);
  });

  it('shows another alert in place while in the background, and fixes its link back in the foreground', async () => {
    const { factory, running } = liveFactory();
    let foreground = true;
    const ongoing = createIosOngoing(factory, () => foreground);
    await ongoing.show(INFO);
    const first = running[0];
    foreground = false;
    await ongoing.show(OTHER);
    expect(first.update).toHaveBeenLastCalledWith(OTHER.props);
    expect(factory.start).toHaveBeenCalledTimes(1);
    foreground = true;
    await ongoing.show(OTHER);
    expect(first.end).toHaveBeenCalledWith('immediate');
    expect(factory.start).toHaveBeenLastCalledWith(OTHER.props, OTHER.url);
    await ongoing.show(OTHER);
    expect(factory.start).toHaveBeenCalledTimes(2);
  });

  it('restarts an activity left from before a relaunch once, in the foreground, since its link is unknown', async () => {
    const { factory, running } = liveFactory();
    factory.start(OTHER.props, OTHER.url);
    const old = running[0];
    factory.start.mockClear();
    const ongoing = createIosOngoing(factory, () => true);
    await ongoing.show(INFO);
    expect(old.end).toHaveBeenCalledWith('immediate');
    expect(factory.start).toHaveBeenCalledWith(PROPS, INFO.url);
    await ongoing.show(INFO);
    expect(factory.start).toHaveBeenCalledTimes(1);
  });

  it('puts only the displayed fields into the activity, never the key, hub id or alert id', async () => {
    const { factory, running } = liveFactory();
    const ongoing = createIosOngoing(factory, () => true);
    const extra = { ...PROPS, key: INFO.key, hubInstanceId: INFO.hubInstanceId, alertId: 9 } as AlertActivityProps;
    await ongoing.show({ ...INFO, props: extra });
    await ongoing.show({ ...INFO, props: extra });
    const started = factory.start.mock.calls[0][0];
    const updated = running[0].update.mock.calls[0] as unknown as [AlertActivityProps];
    for (const state of [started, updated[0]]) {
      expect(Object.keys(state).sort()).toEqual(['firedAt', 'hubName', 'severityLabel', 'title']);
      expect(JSON.stringify(state)).not.toContain(INFO.hubInstanceId);
    }
  });

  it('runs show and endAll one after another, so an end never misses an activity still starting', async () => {
    const gate = deferred();
    const a: ActivityInstance<AlertActivityProps> & { update: jest.Mock; end: jest.Mock } = {
      update: jest.fn(() => gate.promise),
      end: jest.fn(async () => undefined),
    };
    const factory: ActivityFactory<AlertActivityProps> & { getInstances: jest.Mock } = {
      start: jest.fn(),
      getInstances: jest.fn(() => [a]),
    };
    const ongoing = createIosOngoing(factory, () => false);
    const shown = ongoing.show(INFO);
    const ended = ongoing.endAll();
    await Promise.resolve();
    expect(factory.getInstances).toHaveBeenCalledTimes(1);
    expect(a.end).not.toHaveBeenCalled();
    gate.resolve();
    await Promise.all([shown, ended]);
    expect(factory.getInstances).toHaveBeenCalledTimes(2);
    expect(a.end).toHaveBeenCalledWith('immediate');
  });

  it('rejects when ActivityKit refuses, and keeps working afterwards', async () => {
    const a = instance();
    const factory = {
      start: jest.fn(() => {
        throw new Error('Live Activities are disabled');
      }),
      getInstances: jest.fn(() => [] as ReturnType<typeof instance>[]),
    };
    const ongoing = createIosOngoing(factory, () => true);
    await expect(ongoing.show(INFO)).rejects.toThrow('disabled');
    factory.getInstances.mockReturnValue([a]);
    await ongoing.endAll();
    expect(a.end).toHaveBeenCalledWith('immediate');
  });

  it('ends the other activities even when one of them fails to end', async () => {
    const a = instance();
    const b = instance();
    a.end.mockRejectedValue(new Error('gone'));
    const factory = { start: jest.fn(), getInstances: jest.fn(() => [a, b]) };
    await expect(createIosOngoing(factory, () => true).endAll()).rejects.toThrow('gone');
    expect(b.end).toHaveBeenCalledWith('immediate');
  });
});
