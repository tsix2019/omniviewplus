import { createWidget } from 'expo-widgets';

import { findAll, loadLayout, modifier, textElement, texts, type LayoutElement } from '@/test/widgetLayout';

import { WIDGET_NAMES } from '../../../app.config';
import '../android/AlertWidget';
import '../android/DevicesWidget';
import '../android/StatusWidget';
import type { AlertWidgetProps, DevicesWidgetProps, StatusWidgetProps } from '../types';

// The calls the imports above made; jest's clearMocks empties them before each test.
const widgetCalls = [...jest.mocked(createWidget).mock.calls];

function widgetCall(name: string) {
  const call = widgetCalls.find((c) => c[0] === name);
  if (!call) throw new Error(`createWidget was not called for ${name}`);
  return call;
}

const status = loadLayout(widgetCall('OvpStatus')[1], 'android');
const devices = loadLayout(widgetCall('OvpDevices')[1], 'android');
const alert = loadLayout(widgetCall('OvpAlert')[1], 'android');

const LIGHT = { colorScheme: 'light', configuration: undefined };
const DARK = { colorScheme: 'dark', configuration: undefined };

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

const RED = '#FF3B30';
const GREEN = '#34C759';
const MUTED = '#8E8E93';

function root(node: unknown): LayoutElement {
  return node as LayoutElement;
}

function surface(node: unknown): unknown {
  return modifier(root(node), 'background')?.args[0];
}

describe('Android widget registration', () => {
  it('registers the three widgets of the app config', () => {
    expect(widgetCalls.map((c) => c[0]).sort()).toEqual([...WIDGET_NAMES].sort());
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

describe.each([
  ['light', LIGHT, '#FFFFFF', '#1C1C1E'],
  ['dark', DARK, '#1C1C1E', '#FFFFFF'],
] as const)('Android widgets in %s mode', (_mode, env, background, ink) => {
  it('paint their own background and text colour', () => {
    for (const tree of [status(STATUS, env), devices(DEVICES, env), alert(ALERT, env)]) {
      expect(surface(tree)).toBe(background);
      expect(modifier(root(tree), 'fillMaxSize')).toBeDefined();
    }
    expect(textElement(status(STATUS, env), 'Home').props.color).toBe(ink);
    expect(textElement(alert(ALERT, env), 'nas offline').props.color).toBe(ink);
    expect(textElement(status({ ...STATUS, state: 'noHub', message: 'Add' }, env), 'Home').props.color).toBe(ink);
  });
});

describe('Android status widget', () => {
  it('shows the hub, the three counts and the time', () => {
    const tree = status(STATUS, LIGHT);
    expect(texts(tree)).toEqual(['Home', '12', 'Online', '1', 'Offline', '0', 'Firing', 'Updated 09:05']);
    expect(textElement(tree, '12').props.color).toBe(GREEN);
    expect(textElement(tree, '1').props.color).toBe(RED);
    expect(textElement(tree, '0').props.color).toBe(MUTED);
    for (const label of ['Home', 'Online', 'Offline', 'Firing']) expect(textElement(tree, label).props.maxLines).toBe(1);
  });

  it('sizes the count columns by their content, so a two-cell widget does not overflow', () => {
    const tree = status(STATUS, LIGHT);
    const row = findAll(tree, 'Row')[0];
    expect(row).toBeDefined();
    for (const column of findAll(row, 'Column')) expect(modifier(column, 'width')).toBeUndefined();
  });

  it.each(['signedOut', 'noHub', 'loading'] as const)('shows only the message when the state is %s', (state) => {
    const tree = status({ ...STATUS, state, message: `message ${state}`, updated: '' }, LIGHT);
    expect(texts(tree)).toEqual(['Home', `message ${state}`]);
    expect(textElement(tree, `message ${state}`).props.maxLines).toBe(3);
  });

  it('leaves out an empty hub name', () => {
    expect(texts(status({ ...STATUS, state: 'noHub', hubName: '', message: 'Add a server' }, LIGHT))).toEqual([
      'Add a server',
    ]);
  });
});

describe('Android devices widget', () => {
  it('lists the devices with their metrics or their state', () => {
    const tree = devices(DEVICES, LIGHT);
    expect(texts(tree)).toEqual([
      'nas',
      'CPU 12%  Mem 48%  Disk 71%',
      'pi',
      'Offline',
      'spare',
      'Not connected',
      'Updated 09:05',
    ]);
    expect(textElement(tree, 'nas').props.color).toBe(GREEN);
    expect(textElement(tree, 'pi').props.color).toBe(RED);
    expect(textElement(tree, 'spare').props.color).toBe(MUTED);
    for (const t of findAll(tree, 'Text').slice(0, -1)) expect(t.props.maxLines).toBe(1);
  });

  it('gives every row its own key, also when two devices share a name', () => {
    const twins = { ...DEVICES, devices: [DEVICES.devices[0], { ...DEVICES.devices[0] }] };
    const rows = findAll(devices(twins, LIGHT), 'Row');
    expect(rows).toHaveLength(2);
    expect(new Set(rows.map((r) => r.key)).size).toBe(2);
  });

  it.each(['noDevices', 'signedOut', 'noHub', 'loading'] as const)('shows only the message when the state is %s', (state) => {
    const tree = devices({ ...DEVICES, state, devices: [], message: 'Choose devices', updated: '' }, DARK);
    expect(texts(tree)).toEqual(['Home', 'Choose devices']);
  });
});

describe('Android alert widget', () => {
  it('shows the severity, the firing count and the title', () => {
    const tree = alert(ALERT, LIGHT);
    expect(texts(tree)).toEqual(['Critical · 2 firing', 'nas offline', 'Updated 09:05']);
    expect(textElement(tree, 'Critical · 2 firing').props.color).toBe(RED);
    expect(textElement(tree, 'nas offline').props.maxLines).toBe(3);
  });

  it('shows the hub name when nothing fires', () => {
    const quiet = { ...ALERT, firing: 0, title: 'No firing alerts', severity: 'none' as const, severityLabel: '' };
    const tree = alert(quiet, LIGHT);
    expect(texts(tree)).toEqual(['Home', 'No firing alerts', 'Updated 09:05']);
    expect(textElement(tree, 'Home').props.color).toBe(GREEN);
  });

  it('shows no hub name when details are hidden', () => {
    const hidden = { ...ALERT, hubName: '', title: 'Open the app for details' };
    expect(texts(alert(hidden, LIGHT))).toEqual(['Critical · 2 firing', 'Open the app for details', 'Updated 09:05']);
    const quiet = { ...hidden, firing: 0, title: 'No firing alerts', severity: 'none' as const, severityLabel: '' };
    expect(texts(alert(quiet, LIGHT))).toEqual(['No firing alerts', 'Updated 09:05']);
  });

  it.each(['signedOut', 'noHub', 'loading'] as const)('shows only the message when the state is %s', (state) => {
    const empty = { ...ALERT, state, firing: 0, title: '', severity: 'none' as const, severityLabel: '', updated: '' };
    expect(texts(alert({ ...empty, message: 'Wait' }, LIGHT))).toEqual(['Home', 'Wait']);
    expect(texts(alert({ ...empty, hubName: '', message: 'Wait' }, LIGHT))).toEqual(['Wait']);
  });
});
