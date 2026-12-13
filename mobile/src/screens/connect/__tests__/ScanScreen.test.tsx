import { fireEvent, screen } from '@testing-library/react-native';
import { useCameraPermissions } from 'expo-camera';
import { AppState, Linking } from 'react-native';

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
      params: { u: 'https://hub.example.com', c: '12345678', k: KEY },
    });
    expect(JSON.stringify(screen.toJSON())).not.toContain(KEY);
    for (const spy of consoleSpies) {
      expect(spy).not.toHaveBeenCalled();
      spy.mockRestore();
    }
  });

  it('asks for the camera on first use', async () => {
    const { request } = permission('undetermined', true);
    await renderWithProviders(<ScanScreen />);
    expect(request).toHaveBeenCalledTimes(1);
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

  it('reads the permission again when the user comes back from the settings', async () => {
    const listeners: ((state: string) => void)[] = [];
    const remove = jest.fn();
    const addListener = jest.spyOn(AppState, 'addEventListener').mockImplementation((_type, listener) => {
      listeners.push(listener as (state: string) => void);
      return { remove } as unknown as ReturnType<typeof AppState.addEventListener>;
    });
    const { get } = permission('denied', false);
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
