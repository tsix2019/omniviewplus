import { Spacer, Text, VStack } from '@expo/ui/swift-ui';
import { containerBackground, font, foregroundStyle, lineLimit } from '@expo/ui/swift-ui/modifiers';
import { createWidget, type WidgetEnvironment } from 'expo-widgets';
import { PlatformColor } from 'react-native';

import type { AlertWidgetProps } from '../types';

// See StatusWidget.tsx: everything the layout uses is declared in its body.
const AlertWidget = (props: AlertWidgetProps, environment: WidgetEnvironment) => {
  'widget';
  const muted = '#8E8E93';
  const colors: Record<string, string> = { critical: '#FF3B30', warning: '#FF9500', info: '#007AFF', none: '#34C759' };
  const background = containerBackground(PlatformColor('systemBackground'), 'widget');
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
  // With hidden details (pushPrivacy "generic") the hub name is empty: no header when nothing fires.
  const header = props.severity === 'none' ? props.hubName : `${props.severityLabel} · ${props.firingLabel}`;
  const lines = environment.widgetFamily === 'systemSmall' ? 3 : 2;
  return (
    <VStack alignment="leading" spacing={4} modifiers={[background]}>
      {header === '' ? null : (
        <Text modifiers={[font({ size: 12, weight: 'semibold' }), foregroundStyle(colors[props.severity]), lineLimit(1)]}>
          {header}
        </Text>
      )}
      <Text modifiers={[font({ size: 15, weight: 'semibold' }), lineLimit(lines)]}>{props.title}</Text>
      <Spacer />
      <Text modifiers={[font({ size: 10 }), foregroundStyle(muted), lineLimit(1)]}>{props.updated}</Text>
    </VStack>
  );
};

// Shown before the app first writes the widget (English only); the first refresh replaces it.
export default createWidget('OvpAlert', AlertWidget, {
  state: 'noHub',
  message: 'Open the app to add a server',
  hubName: 'OmniViewPlus',
  firing: 0,
  title: '',
  severity: 'none',
  severityLabel: '',
  firingLabel: '',
  updated: '',
});
