import { createLiveActivity, createWidget } from 'expo-widgets';

import {
  findAll,
  loadLayout,
  modifier,
  textElement,
  texts,
  type LayoutElement,
} from '@/test/widgetLayout';

import { WIDGET_NAMES } from '../../../app.config';
import '../ios/AlertActivity';
import '../ios/AlertWidget';
import '../ios/DevicesWidget';
import '../ios/StatusWidget';
import type {
  AlertActivityProps,
  AlertWidgetProps,
  DevicesWidgetProps,
  StatusWidgetProps,
} from '../types';

// The calls the imports above made; jest's clearMocks empties them before each test.
const widgetCalls = [...jest.mocked(createWidget).mock.calls];
const activityCalls = [...jest.mocked(createLiveActivity).mock.calls];

function widgetCall(name: string) {
  const call = widgetCalls.find((c) => c[0] === name);
  if (!call) throw new Error(`createWidget was not called for ${name}`);
  return call;
}

const status = loadLayout(widgetCall('OvpStatus')[1], 'ios');
const devices = loadLayout(widgetCall('OvpDevices')[1], 'ios');
const alert = loadLayout(widgetCall('OvpAlert')[1], 'ios');
const activity = loadLayout(activityCalls[0]?.[1], 'ios');

const SMALL = { widgetFamily: 'systemSmall', colorScheme: 'light', configuration: undefined };
const MEDIUM = { widgetFamily: 'systemMedium', colorScheme: 'dark', configuration: undefined };

const STATUS: StatusWidgetProps = {
  state: 'ok',
  message: '',
  hubName: 'Home',
  online: 12,
  offline: 1,
  firing: 0,
  onlineLabel: 'Online',
  offlineLabel: 'Offline',
  firingLabel: 'Firing',
  updated: 'Updated 09:05',
};

const DEVICES: DevicesWidgetProps = {
  state: 'ok',
  message: '',
  hubName: 'Home',
  devices: [
    { name: 'nas', online: true, status: 'online', cpu: '12%', mem: '48%', disk: '71%' },
    { name: 'pi', online: false, status: 'offline', cpu: '–', mem: '–', disk: '–' },
    { name: 'spare', online: false, status: 'never', cpu: '–', mem: '–', disk: '–' },
  ],
  cpuLabel: 'CPU',
  memLabel: 'Mem',
  diskLabel: 'Disk',
  offlineLabel: 'Offline',
  notConnectedLabel: 'Not connected',
  updated: 'Updated 09:05',
};

const ALERT: AlertWidgetProps = {
  state: 'ok',
  message: '',
  hubName: 'Home',
  firing: 2,
  title: 'nas offline',
  severity: 'critical',
  severityLabel: 'Critical',
  firingLabel: '2 firing',
  updated: 'Updated 09:05',
};

const ACTIVITY: AlertActivityProps = { hubName: 'Home', title: 'disk full', severityLabel: 'Critical', firedAt: 1_000 };

const RED = '#FF3B30';
const GREEN = '#34C759';
const MUTED = '#8E8E93';

function root(node: unknown): LayoutElement {
  return node as LayoutElement;
}

function color(node: LayoutElement): unknown {
  return modifier(node, 'foregroundStyle')?.args[0];
}

/** iOS 17 shows a blank widget unless the root view sets the widget's container background. */
function expectContainerBackground(node: unknown) {
  expect(modifier(root(node), 'containerBackground')?.args).toEqual([{ semantic: ['systemBackground'] }, 'widget']);
}

describe('iOS widget registration', () => {
  it('registers the three widgets of the app config and the Live Activity', () => {
    expect(widgetCalls.map((c) => c[0]).sort()).toEqual([...WIDGET_NAMES].sort());
    expect(activityCalls.map((c) => c[0])).toEqual(['OvpAlertActivity']);
  });

  it('starts every widget with a placeholder that carries no hub data', () => {
    for (const name of WIDGET_NAMES) {
      const initial = widgetCall(name)[2] as { state: string; message: string; devices?: unknown[] };
      expect(initial.state).toBe('noHub');
      expect(initial.message).not.toBe('');
      if (initial.devices) expect(initial.devices).toEqual([]);
    }
    expect(widgetCall('OvpDevices')[2]).toEqual(expect.objectContaining({ notConnectedLabel: expect.any(String) }));
  });
});

describe('iOS status widget', () => {
  it('shows the hub, the three counts and the time', () => {
    const tree = status(STATUS, SMALL);
    expectContainerBackground(tree);
    expect(texts(tree)).toEqual(['Home', '12', 'Online', '1', 'Offline', '0', 'Firing', 'Updated 09:05']);
    expect(color(textElement(tree, '12'))).toBe(GREEN);
    expect(color(textElement(tree, '1'))).toBe(RED);
    expect(color(textElement(tree, '0'))).toBe(MUTED);
  });

  it('uses larger numbers on the medium size and keeps labels on one line', () => {
    const small = status(STATUS, SMALL);
    const medium = status(STATUS, MEDIUM);
    expect(modifier(textElement(small, '12'), 'font')?.args[0]).toEqual({ size: 22, weight: 'bold' });
    expect(modifier(textElement(medium, '12'), 'font')?.args[0]).toEqual({ size: 30, weight: 'bold' });
    for (const label of ['Online', 'Offline', 'Firing']) {
      expect(modifier(textElement(small, label), 'lineLimit')?.args).toEqual([1]);
      expect(modifier(textElement(small, label), 'minimumScaleFactor')).toBeDefined();
    }
  });

  it.each(['signedOut', 'noHub', 'loading'] as const)('shows only the message when the state is %s', (state) => {
    const tree = status({ ...STATUS, state, message: `message ${state}`, updated: '' }, SMALL);
    expectContainerBackground(tree);
    expect(texts(tree)).toEqual(['Home', `message ${state}`]);
  });

  it('leaves out an empty hub name', () => {
    const tree = status({ ...STATUS, state: 'noHub', hubName: '', message: 'Add a server' }, SMALL);
    expect(texts(tree)).toEqual(['Add a server']);
  });
});

describe('iOS devices widget', () => {
  it('lists the devices with their metrics or their state on the medium size', () => {
    const tree = devices(DEVICES, MEDIUM);
    expectContainerBackground(tree);
    expect(texts(tree)).toEqual([
      'nas',
      'CPU 12%  Mem 48%  Disk 71%',
      'pi',
      'Offline',
      'spare',
      'Not connected',
      'Updated 09:05',
    ]);
    expect(color(textElement(tree, 'nas'))).toBe(GREEN);
    expect(color(textElement(tree, 'pi'))).toBe(RED);
    expect(color(textElement(tree, 'spare'))).toBe(MUTED);
  });

  it('gives every row its own key, also when two devices share a name', () => {
    const twins = { ...DEVICES, devices: [DEVICES.devices[0], { ...DEVICES.devices[0] }] };
    const rows = findAll(devices(twins, MEDIUM), 'HStack');
    expect(rows).toHaveLength(2);
    expect(new Set(rows.map((r) => r.key)).size).toBe(2);
  });

  it('shows the first device in detail on the small size', () => {
    const tree = devices(DEVICES, SMALL);
    expect(texts(tree)).toEqual(['nas', 'CPU 12%', 'Mem 48%', 'Disk 71%', 'Updated 09:05']);
  });

  it.each([
    ['offline', 'Offline', RED],
    ['never', 'Not connected', MUTED],
  ] as const)('shows a %s first device without metrics on the small size', (deviceStatus, label, nameColor) => {
    const device = DEVICES.devices.find((d) => d.status === deviceStatus)!;
    const tree = devices({ ...DEVICES, devices: [device] }, SMALL);
    expect(texts(tree)).toEqual([device.name, label, 'Updated 09:05']);
    expect(color(textElement(tree, device.name))).toBe(nameColor);
  });

  it.each(['noDevices', 'signedOut', 'noHub', 'loading'] as const)('shows only the message when the state is %s', (state) => {
    for (const env of [SMALL, MEDIUM]) {
      const tree = devices({ ...DEVICES, state, devices: [], message: 'Choose devices', updated: '' }, env);
      expectContainerBackground(tree);
      expect(texts(tree)).toEqual(['Home', 'Choose devices']);
    }
  });
});

describe('iOS alert widget', () => {
  it('shows the severity, the firing count and the title', () => {
    const tree = alert(ALERT, SMALL);
    expectContainerBackground(tree);
    expect(texts(tree)).toEqual(['Critical · 2 firing', 'nas offline', 'Updated 09:05']);
    expect(color(textElement(tree, 'Critical · 2 firing'))).toBe(RED);
    expect(modifier(textElement(tree, 'nas offline'), 'lineLimit')?.args).toEqual([3]);
    expect(modifier(textElement(alert(ALERT, MEDIUM), 'nas offline'), 'lineLimit')?.args).toEqual([2]);
  });

  it('shows the hub name when nothing fires', () => {
    const quiet = { ...ALERT, firing: 0, title: 'No firing alerts', severity: 'none' as const, severityLabel: '' };
    const tree = alert(quiet, SMALL);
    expect(texts(tree)).toEqual(['Home', 'No firing alerts', 'Updated 09:05']);
    expect(color(textElement(tree, 'Home'))).toBe(GREEN);
  });

  it('shows no hub name when details are hidden', () => {
    const hidden = { ...ALERT, hubName: '', title: 'Open the app for details' };
    expect(texts(alert(hidden, SMALL))).toEqual(['Critical · 2 firing', 'Open the app for details', 'Updated 09:05']);
    const quiet = { ...hidden, firing: 0, title: 'No firing alerts', severity: 'none' as const, severityLabel: '' };
    expect(texts(alert(quiet, SMALL))).toEqual(['No firing alerts', 'Updated 09:05']);
  });

  it.each(['signedOut', 'noHub', 'loading'] as const)('shows only the message when the state is %s', (state) => {
    const empty = { ...ALERT, state, firing: 0, title: '', severity: 'none' as const, severityLabel: '', updated: '' };
    expect(texts(alert({ ...empty, message: 'Wait' }, SMALL))).toEqual(['Home', 'Wait']);
    expect(texts(alert({ ...empty, hubName: '', message: 'Wait' }, SMALL))).toEqual(['Wait']);
  });
});

describe('iOS critical alert Live Activity', () => {
  const ENV = { colorScheme: 'light' };

  function sections(props: AlertActivityProps, env: object = ENV) {
    return activity(props, env) as Record<string, LayoutElement>;
  }

  it('fills the lock screen banner and every Dynamic Island region', () => {
    const s = sections(ACTIVITY);
    expect(Object.keys(s).sort()).toEqual(
      ['banner', 'compactLeading', 'compactTrailing', 'expandedBottom', 'expandedLeading', 'expandedTrailing', 'minimal'].sort(),
    );
    expect(texts(s.banner)).toEqual(['disk full', 'Critical · Home', '']);
    expect(texts(s.expandedBottom)).toEqual(['disk full', 'Home']);
  });

  it('counts up from the time the alert fired', () => {
    const s = sections(ACTIVITY);
    for (const section of [s.banner, s.compactTrailing, s.expandedTrailing]) {
      const timer = findAll(section, 'Text').find((t) => t.props.dateStyle === 'timer');
      expect(timer).toBeDefined();
      expect((timer!.props.date as Date).getTime()).toBe(1_000);
    }
  });

  it('shows no hub name when details are hidden', () => {
    const s = sections({ ...ACTIVITY, hubName: '', title: 'Critical alert' });
    expect(texts(s.banner)).toEqual(['Critical alert', 'Critical', '']);
    expect(texts(s.expandedBottom)).toEqual(['Critical alert']);
  });

  it('dims the warning sign when the screen reduces luminance', () => {
    const icons = (env: object) => Object.values(sections(ACTIVITY, env)).flatMap((s) => findAll(s, 'Image'));
    expect(icons(ENV).length).toBeGreaterThan(0);
    expect(icons(ENV).map((i) => i.props.color)).toEqual(icons(ENV).map(() => RED));
    const dimmed = icons({ ...ENV, isLuminanceReduced: true });
    expect(dimmed.map((i) => i.props.color)).toEqual(dimmed.map(() => '#FFFFFF'));
  });

  it('puts every section in a single root view', () => {
    for (const section of Object.values(sections(ACTIVITY))) {
      expect(Array.isArray(section)).toBe(false);
      expect(typeof section.type).toBe('string');
    }
  });
});
