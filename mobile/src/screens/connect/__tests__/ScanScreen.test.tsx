import { act, fireEvent, screen } from '@testing-library/react-native';
import { useCameraPermissions } from 'expo-camera';
import { AccessibilityInfo, AppState, Linking } from 'react-native';

import { __resetLockForTests, useLock } from '@/security/lockStore';
import { usePrefs } from '@/stores/prefs';
import { resetStores } from '@/test/fixtures';
import { renderWithProviders } from '@/test/render';

import ScanScreen from '../ScanScreen';

jest.mock('expo-router', () => ({
  router: { push: jest.fn(), replace: jest.fn(), dismissTo: jest.fn(), back: jest.fn() },
}));

const { router } = jest.requireMock('expo-router') as { router: Record<'replace', jest.Mock> };
const permissions = useCameraPermissions as jest.Mock;

const KEY = 'AbCdEfGhIjKlMnOpQrSt_-';
const QR = `ovp://pair?u=https%3A%2F%2Fhub.example.com&c=12345678&k=${KEY}`;

type Status = 'granted' | 'denied' | 'undetermined';

function permission(
  status: Status,
  canAskAgain: boolean,
  request = jest.fn(async () => undefined),
  get = jest.fn(async () => undefined),
) {
  permissions.mockImplementation(() => [
    { granted: status === 'granted', canAskAgain, status },
    request,
    get,
  ]);
  return { request, get };
}

describe('ScanScreen', () => {
  it('opens the pairing confirmation for a pairing QR code, once, without logging it', async () => {
    const consoleSpies = (['log', 'info', 'warn', 'error', 'debug'] as const).map((name) =>
      jest.spyOn(console, name).mockImplementation(() => {}),
    );
    permission('granted', true);
    await renderWithProviders(<ScanScreen />);
    const camera = screen.getByTestId('camera-view');
    expect(camera).toHaveProp('barcodeScannerSettings', { barcodeTypes: ['qr'] });
    expect(camera).toHaveProp('facing', 'back');

    await fireEvent(camera, 'barcodeScanned', { data: 'https://example.com', type: 'qr' });
    expect(await screen.findByText('This is not an OmniViewPlus pairing code.')).toBeOnTheScreen();
    expect(router.replace).not.toHaveBeenCalled();

    // A pairing code without its key is not accepted from the camera (P4-e).
    await fireEvent(screen.getByTestId('camera-view'), 'barcodeScanned', {
      data: 'ovp://pair?u=https%3A%2F%2Fhub.example.com&c=12345678',
      type: 'qr',
    });
    expect(router.replace).not.toHaveBeenCalled();

    await fireEvent(screen.getByTestId('camera-view'), 'barcodeScanned', { data: QR, type: 'qr' });
    await fireEvent(screen.getByTestId('camera-view'), 'barcodeScanned', { data: QR, type: 'qr' });
    expect(router.replace).toHaveBeenCalledTimes(1);
    expect(router.replace).toHaveBeenCalledWith({
      pathname: '/connect/pair',
      params: { u: 'https://hub.example.com', c: '12345678', k: KEY, n: expect.stringMatching(/^\d+$/) },
    });
    expect(JSON.stringify(screen.toJSON())).not.toContain(KEY);
    for (const spy of consoleSpies) {
      expect(spy).not.toHaveBeenCalled();
      spy.mockRestore();
    }
  });

  it('asks for the camera on first use, without the denial text behind the system prompt', async () => {
    // The prompt is still up: the request has not answered.
    const { request } = permission('undetermined', true, jest.fn(() => new Promise<undefined>(() => {})));
    await renderWithProviders(<ScanScreen />);
    expect(request).toHaveBeenCalledTimes(1);
    expect(screen.queryByText('Camera access is needed')).toBeNull();
    expect(screen.getByLabelText('Loading…')).toBeBusy();
  });

  it('offers to ask again when the first prompt was dismissed without an answer', async () => {
    const { request } = permission('undetermined', true);
    await renderWithProviders(<ScanScreen />);
    expect(request).toHaveBeenCalledTimes(1);
    expect(await screen.findByRole('button', { name: 'Allow camera access' })).toBeOnTheScreen();
    await fireEvent.press(screen.getByRole('button', { name: 'Allow camera access' }));
    expect(request).toHaveBeenCalledTimes(2);
  });

  it('announces an unknown code once on iOS (live regions are Android only)', async () => {
    const announce = jest.spyOn(AccessibilityInfo, 'announceForAccessibility').mockImplementation(() => {});
    permission('granted', true);
    await renderWithProviders(<ScanScreen />);
    await fireEvent(screen.getByTestId('camera-view'), 'barcodeScanned', { data: 'hello', type: 'qr' });
    await fireEvent(screen.getByTestId('camera-view'), 'barcodeScanned', { data: 'hello', type: 'qr' });
    expect(announce).toHaveBeenCalledTimes(1);
    expect(announce).toHaveBeenCalledWith('This is not an OmniViewPlus pairing code.');
    announce.mockRestore();
  });

  it('offers to ask again and manual entry after a denial', async () => {
    const { request } = permission('denied', true);
    await renderWithProviders(<ScanScreen />);
    expect(screen.getByText('Camera access is needed')).toBeOnTheScreen();
    expect(screen.queryByTestId('camera-view')).toBeNull();
    expect(request).not.toHaveBeenCalled();
    await fireEvent.press(screen.getByRole('button', { name: 'Allow camera access' }));
    expect(request).toHaveBeenCalledTimes(1);
    await fireEvent.press(screen.getByRole('button', { name: 'Enter the address manually' }));
    expect(router.replace).toHaveBeenCalledWith('/connect/manual');
  });

  it('sends the user to system settings when asking is no longer possible, and offers manual entry', async () => {
    permission('denied', false);
    const openSettings = jest.spyOn(Linking, 'openSettings').mockResolvedValue(undefined);
    await renderWithProviders(<ScanScreen />);
    expect(screen.queryByRole('button', { name: 'Allow camera access' })).toBeNull();
    await fireEvent.press(screen.getByRole('button', { name: 'Open system settings' }));
    expect(openSettings).toHaveBeenCalledTimes(1);
    await fireEvent.press(screen.getByRole('button', { name: 'Enter the address manually' }));
    expect(router.replace).toHaveBeenCalledWith('/connect/manual');
    openSettings.mockRestore();
  });

  it.each(['denied', 'granted'] as const)('reads the permission again on return to the app (%s)', async (status) => {
    const listeners: ((state: string) => void)[] = [];
    const remove = jest.fn();
    const addListener = jest.spyOn(AppState, 'addEventListener').mockImplementation((_type, listener) => {
      listeners.push(listener as (state: string) => void);
      return { remove } as unknown as ReturnType<typeof AppState.addEventListener>;
    });
    const { get } = permission(status, false);
    const view = await renderWithProviders(<ScanScreen />);
    expect(listeners).toHaveLength(1);
    listeners[0]('background');
    expect(get).not.toHaveBeenCalled();
    listeners[0]('active');
    expect(get).toHaveBeenCalledTimes(1);
    await view.unmount();
    expect(remove).toHaveBeenCalled();
    addListener.mockRestore();
  });

  it('shows a loading state while the permission is unknown', async () => {
    permissions.mockImplementation(() => [null, jest.fn(async () => undefined), jest.fn(async () => undefined)]);
    await renderWithProviders(<ScanScreen />);
    expect(screen.getByLabelText('Loading…')).toBeBusy();
  });
});

describe('ScanScreen behind the app lock (review M3)', () => {
  beforeEach(async () => {
    await resetStores();
    __resetLockForTests();
    usePrefs.getState().setBiometricLock(true);
    jest.spyOn(AppState, 'addEventListener').mockImplementation(
      () => ({ remove: jest.fn() }) as unknown as ReturnType<typeof AppState.addEventListener>,
    );
  });

  afterEach(() => {
    jest.restoreAllMocks();
  });

  it('keeps the camera off until the owner unlocks', async () => {
    permission('granted', true);
    await renderWithProviders(<ScanScreen />);
    expect(screen.queryByTestId('camera-view')).toBeNull();

    await act(async () => useLock.getState().unlock());
    expect(screen.getByTestId('camera-view')).toBeOnTheScreen();
  });

  it('releases the camera the moment the app is covered', async () => {
    useLock.getState().unlock();
    permission('granted', true);
    await renderWithProviders(<ScanScreen />);
    expect(screen.getByTestId('camera-view')).toBeOnTheScreen();

    await act(async () => useLock.getState().markBackground({ wall: 1, elapsed: 1 }));
    expect(screen.queryByTestId('camera-view')).toBeNull();
    await act(async () => useLock.getState().markForeground(false));
    expect(screen.getByTestId('camera-view')).toBeOnTheScreen();
  });

  it('does not put the camera prompt over the lock screen', async () => {
    const { request } = permission('undetermined', true);
    await renderWithProviders(<ScanScreen />);
    expect(request).not.toHaveBeenCalled();

    await act(async () => useLock.getState().unlock());
    expect(request).toHaveBeenCalledTimes(1);
  });
});
