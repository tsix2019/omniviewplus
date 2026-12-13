import { hubRecord } from '@/test/fixtures';

import { fallbackHub, pairHref, routes, startRoute } from '../routes';

const KEY = 'AbCdEfGhIjKlMnOpQrSt_-';

describe('startRoute', () => {
  it('opens the tabs only for a usable active hub', () => {
    expect(startRoute({ hubs: [], activeHubId: null })).toBe(routes.connect);
    expect(startRoute({ hubs: [hubRecord('a')], activeHubId: 'a' })).toBe(routes.overview);
    expect(startRoute({ hubs: [hubRecord('a', true), hubRecord('b')], activeHubId: 'a' })).toBe(routes.connect);
    expect(startRoute({ hubs: [hubRecord('a')], activeHubId: 'gone' })).toBe(routes.connect);
  });
});

describe('fallbackHub', () => {
  it('prefers the active hub, then any signed-in hub', () => {
    const a = hubRecord('a');
    const b = hubRecord('b');
    expect(fallbackHub({ hubs: [a, b], activeHubId: 'b' })).toBe(b);
    expect(fallbackHub({ hubs: [hubRecord('a', true), b], activeHubId: 'a' })).toBe(b);
    expect(fallbackHub({ hubs: [hubRecord('a', true)], activeHubId: 'a' })).toBeNull();
    expect(fallbackHub({ hubs: [], activeHubId: null })).toBeNull();
  });
});

describe('pairHref', () => {
  it('passes the scanned target as u, c and k, as an ovp://pair link does', () => {
    expect(
      pairHref({ baseUrl: 'https://hub.example.com', code: '12345678', key: KEY, insecure: false }),
    ).toEqual({
      pathname: '/connect/pair',
      params: { u: 'https://hub.example.com', c: '12345678', k: KEY },
    });
  });
});
