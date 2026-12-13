import { HStack, Image, Spacer, Text, VStack } from '@expo/ui/swift-ui';
import { font, foregroundStyle, lineLimit, monospacedDigit, padding } from '@expo/ui/swift-ui/modifiers';
import { createLiveActivity, type LiveActivityEnvironment } from 'expo-widgets';

import type { AlertActivityProps } from '../types';

// The lock screen banner and the Dynamic Island of a firing critical alert.
// The props are the activity's content state: only what it shows, never the
// alert key, the hub instance id or the alert id (those stay in the app; the
// deep link is passed to start() separately). With hidden details
// (pushPrivacy "generic") the hub name is empty and the title is generic.
// See StatusWidget.tsx: everything the layout uses is declared in its body.
const AlertActivity = (props: AlertActivityProps, environment: LiveActivityEnvironment) => {
  'widget';
  const red = environment.isLuminanceReduced ? '#FFFFFF' : '#FF3B30';
  const muted = '#8E8E93';
  const since = new Date(props.firedAt);
  const subtitle = props.hubName === '' ? props.severityLabel : `${props.severityLabel} · ${props.hubName}`;
  return {
    banner: (
      <VStack alignment="leading" spacing={6} modifiers={[padding({ all: 14 })]}>
        <HStack spacing={6}>
          <Image systemName="exclamationmark.triangle.fill" color={red} />
          <Text modifiers={[font({ size: 15, weight: 'bold' }), lineLimit(2)]}>{props.title}</Text>
        </HStack>
        <HStack>
          <Text modifiers={[font({ size: 13 }), foregroundStyle(muted), lineLimit(1)]}>{subtitle}</Text>
          <Spacer />
          <Text date={since} dateStyle="timer" modifiers={[font({ size: 13 }), monospacedDigit()]} />
        </HStack>
      </VStack>
    ),
    compactLeading: <Image systemName="exclamationmark.triangle.fill" color={red} />,
    compactTrailing: <Text date={since} dateStyle="timer" modifiers={[monospacedDigit()]} />,
    minimal: <Image systemName="exclamationmark.triangle.fill" color={red} />,
    expandedLeading: <Image systemName="exclamationmark.triangle.fill" color={red} />,
    expandedTrailing: <Text date={since} dateStyle="timer" modifiers={[monospacedDigit()]} />,
    expandedBottom: (
      <VStack alignment="leading" spacing={2} modifiers={[padding({ all: 8 })]}>
        <Text modifiers={[font({ size: 14, weight: 'semibold' }), lineLimit(2)]}>{props.title}</Text>
        {props.hubName === '' ? null : (
          <Text modifiers={[font({ size: 12 }), foregroundStyle(muted), lineLimit(1)]}>{props.hubName}</Text>
        )}
      </VStack>
    ),
  };
};

export default createLiveActivity('OvpAlertActivity', AlertActivity);
