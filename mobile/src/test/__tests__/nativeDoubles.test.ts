// The plan-4 test doubles in jest.setup.ts, and the Jest transform for the
// ESM-only @noble packages. Later tasks build on both.
import { sha256 } from '@noble/hashes/sha2.js';
import { bytesToHex } from '@noble/hashes/utils.js';
import * as SwiftUI from '@expo/ui/swift-ui';
import * as Compose from '@expo/ui/jetpack-compose';
import * as BackgroundTask from 'expo-background-task';
import * as Crypto from 'expo-crypto';
import { File, Paths } from 'expo-file-system';
import * as Notifications from 'expo-notifications';
import { createLiveActivity, createWidget } from 'expo-widgets';

const ABC_SHA256 = 'ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad';

describe('plan-4 native test doubles', () => {
  it('transforms the ESM-only @noble packages', () => {
    expect(bytesToHex(sha256(new TextEncoder().encode('abc')))).toBe(ABC_SHA256);
  });

  it('computes a real SHA-256 in the expo-crypto double', async () => {
    const digest = await Crypto.digest(Crypto.CryptoDigestAlgorithm.SHA256, new TextEncoder().encode('abc'));
    expect(Buffer.from(digest).toString('hex')).toBe(ABC_SHA256);
  });

  it('renders nothing for any Expo UI component', () => {
    const { Text } = SwiftUI as unknown as Record<string, () => null>;
    const { Column } = Compose as unknown as Record<string, () => null>;
    expect(Text()).toBeNull();
    expect(Column()).toBeNull();
  });

  it('returns a native push token, never an Expo one', async () => {
    const token = await Notifications.getDevicePushTokenAsync();
    expect(token.data).toMatch(/^[0-9a-f]{64}$/);
  });

  it('creates widgets and live activities without native code', () => {
    const widget = createWidget('OvpStatus', () => null as never);
    widget.updateSnapshot({});
    expect(widget.updateSnapshot).toHaveBeenCalledWith({});
    const activity = createLiveActivity('OvpCritical', () => null as never).start({});
    expect(activity.getId()).toBe('activity-1');
  });

  it('reports background tasks as available', async () => {
    expect(await BackgroundTask.getStatusAsync()).toBe(BackgroundTask.BackgroundTaskStatus.Available);
  });

  it('builds file paths in the expo-file-system double', () => {
    const file = new File(Paths.cache, 'update.apk');
    expect(file.uri).toBe('file:///cache/update.apk');
    expect(file.exists).toBe(false);
  });
});
