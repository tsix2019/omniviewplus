import { fireEvent, screen, waitFor } from '@testing-library/react-native';
import * as LocalAuthentication from 'expo-local-authentication';

import PairScreen from '@/screens/connect/PairScreen';
import { usePrefs } from '@/stores/prefs';
import { resetStores } from '@/test/fixtures';
import { renderWithProviders } from '@/test/render';

import { LockGate, LockGuard } from '../LockGate';
import { __resetLockForTests, useLock } from '../lockStore';

jest.mock('expo-router', () => ({
  router: { push: jest.fn(), replace: jest.fn(), dismissTo: jest.fn(), back: jest.fn() },
  useLocalSearchParams: jest.fn(() => ({})),
  useNavigation: jest.fn(() => ({ setParams: jest.fn() })),
}));
jest.mock('@/connect/actions', () => ({
  connectWithCode: jest.fn(),
  connectWithScan: jest.fn(),
  connectWithPassword: jest.fn(),
}));

const expoRouter = jest.requireMock('expo-router') as { useLocalSearchParams: jest.Mock };
const actions = jest.requireMock('@/connect/actions') as { connectWithScan: jest.Mock };
const authenticateAsync = LocalAuthentication.authenticateAsync as jest.Mock;

beforeEach(async () => {
  await resetStores();
  __resetLockForTests();
  authenticateAsync.mockReset();
  // An ovp://pair link has reached the pairing confirmation route behind the gate.
  expoRouter.useLocalSearchParams.mockReturnValue({
    u: 'https://hub.example.com',
    c: '12345678',
    k: 'AbCdEfGhIjKlMnOpQrSt_-',
    n: '1',
  });
  actions.connectWithScan.mockResolvedValue({ hub: { id: 'h1' }, revoke: { outcome: 'revoked', error: null } });
});

async function renderLockedPairing(): Promise<void> {
  usePrefs.getState().setBiometricLock(true);
  await renderWithProviders(
    <>
      <LockGuard>
        <PairScreen />
      </LockGuard>
      <LockGate />
    </>,
  );
}

describe('a pairing link that arrives while the app is locked', () => {
  it('waits behind the lock: nothing is shown, reachable or sent', async () => {
    authenticateAsync.mockResolvedValue({ success: false, error: 'user_cancel' });
    await renderLockedPairing();
    expect(await screen.findByText('Authentication failed. Try again.')).toBeOnTheScreen();

    expect(screen.queryByText('https://hub.example.com')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Pair' })).toBeNull();
    // Even a press that reaches the hidden button does nothing.
    await fireEvent.press(screen.getByRole('button', { name: 'Pair', includeHiddenElements: true }));
    expect(actions.connectWithScan).not.toHaveBeenCalled();
    expect(useLock.getState().phase).not.toBe('unlocked');
  });

  it('shows the confirmation after unlocking, and pairs only when the user confirms', async () => {
    authenticateAsync.mockResolvedValue({ success: true });
    await renderLockedPairing();
    await waitFor(() => expect(screen.queryByTestId('lock-gate')).toBeNull());

    expect(screen.getByText('https://hub.example.com')).toBeOnTheScreen();
    expect(actions.connectWithScan).not.toHaveBeenCalled();
    await fireEvent.press(screen.getByRole('button', { name: 'Pair' }));
    await waitFor(() => expect(actions.connectWithScan).toHaveBeenCalledTimes(1));
  });
});
