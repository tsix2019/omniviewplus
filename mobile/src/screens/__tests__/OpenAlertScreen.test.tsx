import { act } from '@testing-library/react-native';
import { Redirect, useLocalSearchParams } from 'expo-router';

import { __resetLockForTests, useLock } from '@/security/lockStore';
import { __resetHubsForTests, useHubs } from '@/stores/hubs';
import { usePrefs } from '@/stores/prefs';
import { renderWithProviders } from '@/test/render';

import OpenAlertScreen from '../OpenAlertScreen';

jest.mock('expo-router', () => ({
  Redirect: jest.fn(() => null),
  useLocalSearchParams: jest.fn(),
  router: { push: jest.fn(), replace: jest.fn() },
}));

jest.mock('@/stores/hydration', () => ({ useStoresHydrated: () => true }));

const HUB_A = 'a'.repeat(32);

beforeEach(() => {
  __resetHubsForTests();
  __resetLockForTests();
  usePrefs.getState().setBiometricLock(false);
  useHubs.setState({
    hubs: [
      { id: 'h1', baseUrl: 'https://one.example.com', name: 'one', instanceId: 'b'.repeat(32), version: null, user: { id: 1, username: 'u', role: 'viewer' }, addedAt: 0, signedOut: false },
      { id: 'h2', baseUrl: 'https://two.example.com', name: 'two', instanceId: HUB_A, version: null, user: { id: 1, username: 'u', role: 'viewer' }, addedAt: 0, signedOut: false },
      { id: 'h3', baseUrl: 'https://three.example.com', name: 'three', instanceId: 'd'.repeat(32), version: null, user: { id: 1, username: 'u', role: 'viewer' }, addedAt: 0, signedOut: true },
    ],
    activeHubId: 'h1',
  });
});

describe('OpenAlertScreen', () => {
  it('switches hub and redirects to the alert', async () => {
    jest.mocked(useLocalSearchParams).mockReturnValue({ hub: HUB_A, alert: '9' });
    await renderWithProviders(<OpenAlertScreen />);
    expect(useHubs.getState().activeHubId).toBe('h2');
    expect(jest.mocked(Redirect).mock.calls.at(-1)?.[0]).toEqual({ href: '/alert/9' });
  });

  it('goes to the start screen for an unknown hub', async () => {
    jest.mocked(useLocalSearchParams).mockReturnValue({ hub: 'c'.repeat(32), alert: '9' });
    await renderWithProviders(<OpenAlertScreen />);
    expect(useHubs.getState().activeHubId).toBe('h1');
    expect(jest.mocked(Redirect).mock.calls.at(-1)?.[0]).toEqual({ href: '/' });
  });

  it('goes to the start screen for a hub the user is signed out of', async () => {
    jest.mocked(useLocalSearchParams).mockReturnValue({ hub: 'd'.repeat(32), alert: '9' });
    await renderWithProviders(<OpenAlertScreen />);
    expect(useHubs.getState().activeHubId).toBe('h1');
    expect(jest.mocked(Redirect).mock.calls.at(-1)?.[0]).toEqual({ href: '/' });
  });

  it('opens the alert list when the link has no usable alert id', async () => {
    jest.mocked(useLocalSearchParams).mockReturnValue({ hub: HUB_A, alert: '9x' });
    await renderWithProviders(<OpenAlertScreen />);
    expect(useHubs.getState().activeHubId).toBe('h2');
    expect(jest.mocked(Redirect).mock.calls.at(-1)?.[0]).toEqual({ href: '/alerts' });
  });

  it('waits for the app lock before switching hub or opening anything', async () => {
    usePrefs.getState().setBiometricLock(true); // cold start: locked
    jest.mocked(useLocalSearchParams).mockReturnValue({ hub: HUB_A, alert: '9' });
    await renderWithProviders(<OpenAlertScreen />);
    expect(useHubs.getState().activeHubId).toBe('h1');
    expect(Redirect).not.toHaveBeenCalled();
    await act(async () => {
      useLock.getState().unlock();
    });
    expect(useHubs.getState().activeHubId).toBe('h2');
    expect(jest.mocked(Redirect).mock.calls.at(-1)?.[0]).toEqual({ href: '/alert/9' });
  });
});
