import type * as FeaturesModule from '../features';

function loadWithChannel(value: unknown): typeof FeaturesModule {
  let mod!: typeof FeaturesModule;
  jest.isolateModules(() => {
    jest.doMock('expo-constants', () => ({
      __esModule: true,
      default: { expoConfig: { extra: { channel: value } } },
    }));
    mod = require('../features');
  });
  return mod;
}

describe('feature table', () => {
  it('direct has everything on', () => {
    const { channel, features } = loadWithChannel('direct');
    expect(channel).toBe('direct');
    expect(features).toEqual({
      inAppUpdate: true,
      donateLinks: true,
      contactAuthor: true,
      push: true,
      widgets: true,
    });
  });

  it('store hides self-update and donation links only', () => {
    const { channel, features } = loadWithChannel('store');
    expect(channel).toBe('store');
    expect(features).toEqual({
      inAppUpdate: false,
      donateLinks: false,
      contactAuthor: true,
      push: true,
      widgets: true,
    });
  });

  it('falls back to direct when the channel is missing or unknown', () => {
    expect(loadWithChannel(undefined).channel).toBe('direct');
    expect(loadWithChannel('beta').channel).toBe('direct');
  });

  it('featuresFor returns the row of the table', () => {
    const { featuresFor } = loadWithChannel('direct');
    expect(featuresFor('store').inAppUpdate).toBe(false);
    expect(featuresFor('direct').inAppUpdate).toBe(true);
  });
});
