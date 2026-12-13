import { Column, Row, Text } from '@expo/ui/jetpack-compose';
import { background, fillMaxSize, padding, paddingAll } from '@expo/ui/jetpack-compose/modifiers';
import { createWidget, type WidgetEnvironment } from 'expo-widgets';

import type { StatusWidgetProps } from '../types';

// A 'widget' function is turned into source text and evaluated by the widget
// runtime: no hooks, and nothing from outside the function body except the
// Expo UI components and modifiers. Glance draws no system background, so
// the layout picks its colours from the colour scheme.
const StatusWidget = (props: StatusWidgetProps, environment: WidgetEnvironment) => {
  'widget';
  const dark = environment.colorScheme === 'dark';
  const surface = dark ? '#1C1C1E' : '#FFFFFF';
  const ink = dark ? '#FFFFFF' : '#1C1C1E';
  const muted = '#8E8E93';
  const green = '#34C759';
  const red = '#FF3B30';
  const orange = '#FF9500';
  const hubLine =
    props.hubName === '' ? null : (
      <Text color={ink} maxLines={1} style={{ fontSize: 13, fontWeight: 'bold' }}>
        {props.hubName}
      </Text>
    );
  if (props.state !== 'ok') {
    return (
      <Column modifiers={[fillMaxSize(), background(surface), paddingAll(12)]}>
        {hubLine}
        <Text color={muted} maxLines={3} style={{ fontSize: 12 }}>
          {props.message}
        </Text>
      </Column>
    );
  }
  // Columns take the width of their content plus a gap, so a two-cell widget
  // (about 110 dp) does not cut off the third count.
  const gap = padding(0, 0, 10, 0);
  return (
    <Column modifiers={[fillMaxSize(), background(surface), paddingAll(12)]}>
      {hubLine}
      <Row>
        <Column modifiers={[gap]}>
          <Text color={green} maxLines={1} style={{ fontSize: 22, fontWeight: 'bold' }}>
            {String(props.online)}
          </Text>
          <Text color={muted} maxLines={1} style={{ fontSize: 11 }}>
            {props.onlineLabel}
          </Text>
        </Column>
        <Column modifiers={[gap]}>
          <Text color={props.offline > 0 ? red : muted} maxLines={1} style={{ fontSize: 22, fontWeight: 'bold' }}>
            {String(props.offline)}
          </Text>
          <Text color={muted} maxLines={1} style={{ fontSize: 11 }}>
            {props.offlineLabel}
          </Text>
        </Column>
        <Column>
          <Text color={props.firing > 0 ? orange : muted} maxLines={1} style={{ fontSize: 22, fontWeight: 'bold' }}>
            {String(props.firing)}
          </Text>
          <Text color={muted} maxLines={1} style={{ fontSize: 11 }}>
            {props.firingLabel}
          </Text>
        </Column>
      </Row>
      <Text color={muted} maxLines={1} style={{ fontSize: 10 }}>
        {props.updated}
      </Text>
    </Column>
  );
};

// Shown before the app first writes the widget (English only: the widget has
// no language packs); the first refresh replaces it.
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
