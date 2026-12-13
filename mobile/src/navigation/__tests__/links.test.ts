import type { HubRecord } from '@/stores/hubs';
import { __resetHubsForTests, useHubs } from '@/stores/hubs';
import { hubRecord } from '@/test/fixtures';

import {
  alertHref,
  alertReviewHref,
  deviceHref,
  hubForInstance,
  openAlertFromPush,
  openAlertReviewFromPush,
  openDeviceFromPush,
  panelDeviceUrl,
  parseIdParam,
  probeHref,
  screenRoutes,
  statusPageUrl,
} from '../links';

jest.mock('expo-router', () => ({ router: { push: jest.fn() } }));

const { router } = jest.requireMock('expo-router') as { router: Record<'push', jest.Mock> };

function hub(id: string, instanceId: string | null, signedOut = false): HubRecord {
  return { ...hubRecord(id, signedOut), instanceId };
}

beforeEach(() => {
  __resetHubsForTests();
});

describe('links', () => {
  it('builds screen paths', () => {
    expect(deviceHref(4)).toBe('/device/4');
    expect(alertHref(9)).toBe('/alert/9');
    expect(probeHref(3)).toBe('/probe/3');
    expect(probeHref(3, null)).toBe('/probe/3');
    expect(probeHref(3, 4)).toBe('/probe/3?device=4');
    expect(screenRoutes.probes).toBe('/overview/probes');
  });

  it('accepts only positive integer ids', () => {
    expect(parseIdParam('12')).toBe(12);
    expect(parseIdParam(['7', '8'])).toBe(7);
    expect(parseIdParam('0')).toBeNull();
    expect(parseIdParam('-1')).toBeNull();
    expect(parseIdParam('1.5')).toBeNull();
    expect(parseIdParam('abc')).toBeNull();
    expect(parseIdParam(undefined)).toBeNull();
  });

  it('builds web panel and status page addresses', () => {
    expect(panelDeviceUrl('https://mon.example.com/', 4)).toBe('https://mon.example.com/devices/4');
    expect(statusPageUrl('https://mon.example.com/ovp', 'home lab')).toBe('https://mon.example.com/ovp/status/home%20lab');
  });

  it('rejects unsafe ids and encodes slugs', () => {
    expect(parseIdParam('12345678901234567')).toBeNull();
    expect(parseIdParam('9007199254740993')).toBeNull();
    expect(statusPageUrl('https://mon.example.com', 'a/b?c#d')).toBe('https://mon.example.com/status/a%2Fb%3Fc%23d');
  });

  it('opens an alert of the hub named in a push', () => {
    useHubs.setState({ hubs: [hub('a', 'inst-a'), hub('b', 'inst-b'), hub('c', 'inst-c', true)], activeHubId: 'a' });
    expect(hubForInstance(useHubs.getState(), 'inst-c')).toBeNull();
    expect(openAlertFromPush('inst-b', 9)).toBe(true);
    expect(useHubs.getState().activeHubId).toBe('b');
    expect(router.push).toHaveBeenCalledWith('/alert/9');
    expect(openAlertFromPush('inst-x', 9)).toBe(false);
    expect(openAlertFromPush('inst-c', 9)).toBe(false);
    expect(router.push).toHaveBeenCalledTimes(1);
  });

  it('opens a device of the hub named in a push', () => {
    useHubs.setState({ hubs: [hub('a', 'inst-a'), hub('b', 'inst-b')], activeHubId: 'a' });
    expect(openDeviceFromPush('inst-b', 4)).toBe(true);
    expect(useHubs.getState().activeHubId).toBe('b');
    expect(router.push).toHaveBeenCalledWith('/device/4');
  });

  it('opens an alert for review on the hub named in a push (P4-s)', () => {
    expect(alertReviewHref(9)).toBe('/alert/9?review=ack');
    useHubs.setState({ hubs: [hub('a', 'inst-a'), hub('b', 'inst-b'), hub('c', 'inst-c', true)], activeHubId: 'a' });
    expect(openAlertReviewFromPush('inst-b', 9)).toBe(true);
    expect(useHubs.getState().activeHubId).toBe('b');
    expect(router.push).toHaveBeenCalledWith('/alert/9?review=ack');
    expect(openAlertReviewFromPush('inst-c', 9)).toBe(false);
    expect(router.push).toHaveBeenCalledTimes(1);
  });
});
