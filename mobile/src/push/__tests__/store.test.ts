import AsyncStorage from '@react-native-async-storage/async-storage';

import { restorePushStatus, usePushStatus } from '../store';

beforeEach(async () => {
  usePushStatus.setState({ hubs: {} });
  await AsyncStorage.clear();
});

describe('usePushStatus', () => {
  it('records and forgets the answer of each hub', () => {
    const state = { registered: true, pushAvailable: false, error: null, at: 5 };
    usePushStatus.getState().setHubState('h1', state);
    usePushStatus.getState().setHubState('h2', { ...state, registered: false });
    expect(usePushStatus.getState().hubs.h1).toEqual(state);
    usePushStatus.getState().forgetHub('h1');
    expect(Object.keys(usePushStatus.getState().hubs)).toEqual(['h2']);
  });

  it('persists the answers under its own key and nothing else', async () => {
    usePushStatus.getState().setHubState('h1', { registered: true, pushAvailable: true, error: null, at: 5 });
    const stored = JSON.parse((await AsyncStorage.getItem('ovp.pushStatus.v1')) ?? '{}');
    expect(stored.state).toEqual({ hubs: { h1: { registered: true, pushAvailable: true, error: null, at: 5 } } });
  });
});

describe('restorePushStatus', () => {
  it('keeps well-formed entries and drops damaged ones', () => {
    expect(
      restorePushStatus({
        hubs: {
          ok: { registered: true, pushAvailable: false, error: 'errors.network', at: 3 },
          noError: { registered: false, pushAvailable: true, error: null, at: 4 },
          bad1: { registered: 'yes', pushAvailable: false, error: null, at: 1 },
          bad2: { registered: true, pushAvailable: false, error: 5, at: 1 },
          bad3: { registered: true, pushAvailable: false, error: null, at: 'now' },
          bad4: null,
        },
      }),
    ).toEqual({
      hubs: {
        ok: { registered: true, pushAvailable: false, error: 'errors.network', at: 3 },
        noError: { registered: false, pushAvailable: true, error: null, at: 4 },
      },
    });
    expect(restorePushStatus(null)).toEqual({ hubs: {} });
    expect(restorePushStatus({ hubs: [1, 2] })).toEqual({ hubs: {} });
  });

  it('never restores a field it does not know, such as a token', () => {
    const restored = restorePushStatus({
      hubs: { h1: { registered: true, pushAvailable: true, error: null, at: 1, token: 'ab'.repeat(32) } },
    });
    expect(JSON.stringify(restored)).not.toContain('abab');
  });
});
