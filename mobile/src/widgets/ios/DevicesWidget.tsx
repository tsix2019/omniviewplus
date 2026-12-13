import { HStack, Spacer, Text, VStack } from '@expo/ui/swift-ui';
import {
  containerBackground,
  font,
  foregroundStyle,
  lineLimit,
  minimumScaleFactor,
} from '@expo/ui/swift-ui/modifiers';
import { createWidget, type WidgetEnvironment } from 'expo-widgets';
import { PlatformColor } from 'react-native';

import type { DeviceCell, DevicesWidgetProps } from '../types';

// See StatusWidget.tsx: everything the layout uses is declared in its body.
const DevicesWidget = (props: DevicesWidgetProps, environment: WidgetEnvironment) => {
  'widget';
  const muted = '#8E8E93';
  const green = '#34C759';
  const red = '#FF3B30';
  const background = containerBackground(PlatformColor('systemBackground'), 'widget');
  // A device that never connected is neither online nor offline (as in the overview).
  const nameColor = (d: DeviceCell) => (d.status === 'online' ? green : d.status === 'offline' ? red : muted);
  const stateLabel = (d: DeviceCell) => (d.status === 'offline' ? props.offlineLabel : props.notConnectedLabel);
  if (props.state !== 'ok') {
    return (
      <VStack alignment="leading" spacing={4} modifiers={[background]}>
        {props.hubName === '' ? null : (
          <Text modifiers={[font({ size: 13, weight: 'semibold' }), lineLimit(1)]}>{props.hubName}</Text>
        )}
        <Text modifiers={[font({ size: 12 }), foregroundStyle(muted), lineLimit(3)]}>{props.message}</Text>
      </VStack>
    );
  }
  const updated = (
    <Text modifiers={[font({ size: 10 }), foregroundStyle(muted), lineLimit(1)]}>{props.updated}</Text>
  );
  if (environment.widgetFamily === 'systemSmall') {
    const d = props.devices[0];
    if (!d) {
      return (
        <VStack alignment="leading" spacing={4} modifiers={[background]}>
          <Spacer />
          {updated}
        </VStack>
      );
    }
    const metric = [font({ size: 13 }), lineLimit(1), minimumScaleFactor(0.7)];
    const cpu = `${props.cpuLabel} ${d.cpu}`;
    const mem = `${props.memLabel} ${d.mem}`;
    const disk = `${props.diskLabel} ${d.disk}`;
    return (
      <VStack alignment="leading" spacing={4} modifiers={[background]}>
        <Text modifiers={[font({ size: 14, weight: 'semibold' }), lineLimit(1), foregroundStyle(nameColor(d))]}>
          {d.name}
        </Text>
        {d.status === 'online' ? <Text modifiers={metric}>{cpu}</Text> : null}
        {d.status === 'online' ? <Text modifiers={metric}>{mem}</Text> : null}
        {d.status === 'online' ? <Text modifiers={metric}>{disk}</Text> : null}
        {d.status === 'online' ? null : (
          <Text modifiers={[font({ size: 13 }), foregroundStyle(muted), lineLimit(1)]}>{stateLabel(d)}</Text>
        )}
        <Spacer />
        {updated}
      </VStack>
    );
  }
  return (
    <VStack alignment="leading" spacing={4} modifiers={[background]}>
      {props.devices.map((d, i) => {
        const line =
          d.status === 'online'
            ? `${props.cpuLabel} ${d.cpu}  ${props.memLabel} ${d.mem}  ${props.diskLabel} ${d.disk}`
            : stateLabel(d);
        // Names need not be unique; the position is.
        return (
          <HStack key={String(i)} spacing={8}>
            <Text modifiers={[font({ size: 13, weight: 'semibold' }), lineLimit(1), foregroundStyle(nameColor(d))]}>
              {d.name}
            </Text>
            <Spacer />
            <Text modifiers={[font({ size: 12 }), foregroundStyle(muted), lineLimit(1), minimumScaleFactor(0.7)]}>
              {line}
            </Text>
          </HStack>
        );
      })}
      <Spacer />
      {updated}
    </VStack>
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
