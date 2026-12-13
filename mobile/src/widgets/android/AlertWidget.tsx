import { Column, Text } from '@expo/ui/jetpack-compose';
import { background, fillMaxSize, paddingAll } from '@expo/ui/jetpack-compose/modifiers';
import { createWidget, type WidgetEnvironment } from 'expo-widgets';

import type { AlertWidgetProps } from '../types';

// See StatusWidget.tsx: everything the layout uses is declared in its body.
const AlertWidget = (props: AlertWidgetProps, environment: WidgetEnvironment) => {
  'widget';
  const dark = environment.colorScheme === 'dark';
  const surface = dark ? '#1C1C1E' : '#FFFFFF';
  const ink = dark ? '#FFFFFF' : '#1C1C1E';
  const muted = '#8E8E93';
  const colors: Record<string, string> = { critical: '#FF3B30', warning: '#FF9500', info: '#007AFF', none: '#34C759' };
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
  // With hidden details (pushPrivacy "generic") the hub name is empty: no header when nothing fires.
  const header = props.severity === 'none' ? props.hubName : `${props.severityLabel} · ${props.firingLabel}`;
  return (
    <Column modifiers={[fillMaxSize(), background(surface), paddingAll(12)]}>
      {header === '' ? null : (
        <Text color={colors[props.severity]} maxLines={1} style={{ fontSize: 12, fontWeight: 'bold' }}>
          {header}
        </Text>
      )}
      <Text color={ink} maxLines={3} style={{ fontSize: 15, fontWeight: 'bold' }}>
        {props.title}
      </Text>
      <Text color={muted} maxLines={1} style={{ fontSize: 10 }}>
        {props.updated}
      </Text>
    </Column>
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
