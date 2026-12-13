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

import type { StatusWidgetProps } from '../types';

// A 'widget' function is turned into source text and evaluated by the widget
// extension: no hooks, and nothing from outside the function body except the
// Expo UI components and modifiers (and PlatformColor).
const StatusWidget = (props: StatusWidgetProps, environment: WidgetEnvironment) => {
  'widget';
  const muted = '#8E8E93';
  const green = '#34C759';
  const red = '#FF3B30';
  const orange = '#FF9500';
  const background = containerBackground(PlatformColor('systemBackground'), 'widget');
  const hubLine =
    props.hubName === '' ? null : (
      <Text modifiers={[font({ size: 13, weight: 'semibold' }), lineLimit(1)]}>{props.hubName}</Text>
    );
  if (props.state !== 'ok') {
    return (
      <VStack alignment="leading" spacing={4} modifiers={[background]}>
        {hubLine}
        <Text modifiers={[font({ size: 12 }), foregroundStyle(muted), lineLimit(3)]}>{props.message}</Text>
      </VStack>
    );
  }
  const small = environment.widgetFamily === 'systemSmall';
  const size = small ? 22 : 30;
  const label = [font({ size: 11 }), foregroundStyle(muted), lineLimit(1), minimumScaleFactor(0.7)];
  return (
    <VStack alignment="leading" spacing={6} modifiers={[background]}>
      {hubLine}
      <HStack spacing={small ? 8 : 12}>
        <VStack alignment="leading" spacing={0}>
          <Text modifiers={[font({ size, weight: 'bold' }), foregroundStyle(green)]}>{String(props.online)}</Text>
          <Text modifiers={label}>{props.onlineLabel}</Text>
        </VStack>
        <VStack alignment="leading" spacing={0}>
          <Text modifiers={[font({ size, weight: 'bold' }), foregroundStyle(props.offline > 0 ? red : muted)]}>
            {String(props.offline)}
          </Text>
          <Text modifiers={label}>{props.offlineLabel}</Text>
        </VStack>
        <VStack alignment="leading" spacing={0}>
          <Text modifiers={[font({ size, weight: 'bold' }), foregroundStyle(props.firing > 0 ? orange : muted)]}>
            {String(props.firing)}
          </Text>
          <Text modifiers={label}>{props.firingLabel}</Text>
        </VStack>
      </HStack>
      <Spacer />
      <Text modifiers={[font({ size: 10 }), foregroundStyle(muted), lineLimit(1)]}>{props.updated}</Text>
    </VStack>
  );
};

// Shown before the app first writes the widget (English only: the widget
// extension has no language packs); the first refresh replaces it.
export default createWidget('OvpStatus', StatusWidget, {
  state: 'noHub',
  message: 'Open the app to add a server',
  hubName: 'OmniViewPlus',
  online: 0,
  offline: 0,
  firing: 0,
  onlineLabel: '',
  offlineLabel: '',
  firingLabel: '',
  updated: '',
});
