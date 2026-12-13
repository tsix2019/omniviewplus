import { Platform } from 'react-native';

import { currentPlatform, deviceInfo, pickDeviceName } from '../device';

describe('pickDeviceName', () => {
  it('prefers the model name', () => {
    expect(pickDeviceName('iPhone 17', "Ann's iPhone", 'ios')).toBe('iPhone 17');
    expect(pickDeviceName(null, 'Pixel 9', 'android')).toBe('Pixel 9');
  });

  it('never returns an empty name', () => {
    expect(pickDeviceName('  ', undefined, 'android')).toBe('Android');
    expect(pickDeviceName(null, null, 'ios')).toBe('iPhone');
    expect(pickDeviceName('　\n', ' \t', 'ios')).toBe('iPhone');
  });

  it('trims to 64 code points without splitting an emoji', () => {
    expect(pickDeviceName('x'.repeat(100), null, 'ios')).toHaveLength(64);
    const name = Array.from(pickDeviceName('\u{1F4F1}'.repeat(70), null, 'ios'));
    expect(name).toHaveLength(64);
    expect(name.every((c) => c === '\u{1F4F1}')).toBe(true);
    expect(pickDeviceName('  Pixel  ', null, 'android')).toBe('Pixel');
  });
});

describe('deviceInfo', () => {
  it('describes this phone for the hub', () => {
    expect(deviceInfo()).toEqual({
      name: 'Test Phone',
      platform: Platform.OS === 'ios' ? 'ios' : 'android',
      app_version: '0.0.0-test',
    });
    expect(currentPlatform()).toBe(deviceInfo().platform);
  });
});
