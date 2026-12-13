import { Column, Row, Text } from '@expo/ui/jetpack-compose';
import { background, fillMaxSize, fillMaxWidth, paddingAll, width } from '@expo/ui/jetpack-compose/modifiers';
import { createWidget, type WidgetEnvironment } from 'expo-widgets';

import type { DeviceCell, DevicesWidgetProps } from '../types';

// See StatusWidget.tsx: everything the layout uses is declared in its body.
const DevicesWidget = (props: DevicesWidgetProps, environment: WidgetEnvironment) => {
  'widget';
  const dark = environment.colorScheme === 'dark';
  const surface = dark ? '#1C1C1E' : '#FFFFFF';
  const ink = dark ? '#FFFFFF' : '#1C1C1E';
  const muted = '#8E8E93';
  const red = '#FF3B30';
  const green = '#34C759';
  // A device that never connected is neither online nor offline (as in the overview).
  const nameColor = (d: DeviceCell) => (d.status === 'online' ? green : d.status === 'offline' ? red : muted);
  if (props.state !== 'ok') {
    return (
      <Column modifiers={[fillMaxSize(), background(surface), paddingAll(12)]}>
        {props.hubName === '' ? null : (
          <Text color={ink} maxLines={1} style={{ fontSize: 13, fontWeight: 'bold' }}>
            {props.hubName}
          </Text>
        )}
        <Text color={muted} maxLines={3} style={{ fontSize: 12 }}>
          {props.message}
        </Text>
      </Column>
    );
  }
  return (
    <Column modifiers={[fillMaxSize(), background(surface), paddingAll(10)]}>
      {props.devices.map((d, i) => {
        const line =
          d.status === 'online'
            ? `${props.cpuLabel} ${d.cpu}  ${props.memLabel} ${d.mem}  ${props.diskLabel} ${d.disk}`
            : d.status === 'offline'
              ? props.offlineLabel
              : props.notConnectedLabel;
        // Names need not be unique; the position is.
        return (
          <Row key={String(i)} modifiers={[fillMaxWidth()]}>
            <Column modifiers={[width(84)]}>
              <Text color={nameColor(d)} maxLines={1} style={{ fontSize: 13, fontWeight: 'bold' }}>
                {d.name}
              </Text>
            </Column>
            <Text color={d.status === 'online' ? ink : muted} maxLines={1} style={{ fontSize: 11 }}>
              {line}
            </Text>
          </Row>
        );
      })}
      <Text color={muted} maxLines={1} style={{ fontSize: 10 }}>
        {props.updated}
      </Text>
    </Column>
  );
};

// Shown before the app first writes the widget (English only); the first refresh replaces it.
export default createWidget('OvpDevices', DevicesWidget, {
  state: 'noHub',
  message: 'Open the app to add a server',
  hubName: 'OmniViewPlus',
  devices: [],
  cpuLabel: 'CPU',
  memLabel: 'Mem',
  diskLabel: 'Disk',
  offlineLabel: '',
  notConnectedLabel: '',
  updated: '',
});
