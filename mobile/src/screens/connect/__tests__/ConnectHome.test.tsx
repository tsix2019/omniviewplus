import { fireEvent, screen } from '@testing-library/react-native';

import { __resetHubsForTests, useHubs, type HubRecord } from '@/stores/hubs';
import { hubRecord } from '@/test/fixtures';
import { renderWithProviders } from '@/test/render';

import ConnectHome from '../ConnectHome';

jest.mock('expo-router', () => ({
  router: { push: jest.fn(), replace: jest.fn(), dismissTo: jest.fn(), back: jest.fn() },
}));

const { router } = jest.requireMock('expo-router') as {
  router: Record<'push' | 'replace' | 'dismissTo' | 'back', jest.Mock>;
};

function hub(id: string, name: string, signedOut = false): HubRecord {
  return { ...hubRecord(id, signedOut), name };
}

beforeEach(() => {
  __resetHubsForTests();
});

describe('ConnectHome', () => {
  it('offers scanning and manual entry', async () => {
    await renderWithProviders(<ConnectHome />);
    expect(screen.getByText('Add your OmniViewPlus server to get started.')).toBeOnTheScreen();
    expect(screen.getByText(/single sign-on must pair by QR code/)).toBeOnTheScreen();
    expect(screen.queryByRole('button', { name: 'Cancel' })).toBeNull();
    expect(screen.queryByText('Signed out')).toBeNull();

    await fireEvent.press(screen.getByRole('button', { name: 'Scan the pairing QR code' }));
    expect(router.push).toHaveBeenLastCalledWith('/connect/scan');

    await fireEvent.press(screen.getByRole('button', { name: 'Enter the address manually' }));
    expect(router.push).toHaveBeenLastCalledWith('/connect/manual');
  });

  it('explains that the active hub signed this phone out', async () => {
    useHubs.setState({ hubs: [hub('h1', 'Home', true)], activeHubId: 'h1' });
    await renderWithProviders(<ConnectHome />);
    expect(screen.getByText('Signed out')).toBeOnTheScreen();
    expect(screen.getByText('This phone was signed out of Home. Add the server again to continue.')).toBeOnTheScreen();
    expect(screen.queryByRole('button', { name: 'Cancel' })).toBeNull();
  });

  it('can switch back to another signed-in hub', async () => {
    useHubs.setState({ hubs: [hub('h1', 'Home', true), hub('h2', 'Office')], activeHubId: 'h1' });
    await renderWithProviders(<ConnectHome />);
    await fireEvent.press(screen.getByRole('button', { name: 'Cancel' }));
    expect(useHubs.getState().activeHubId).toBe('h2');
    expect(router.dismissTo).toHaveBeenCalledWith('/overview');
  });

  it('keeps a usable active hub when cancelling', async () => {
    useHubs.setState({ hubs: [hub('h1', 'Home'), hub('h2', 'Office')], activeHubId: 'h2' });
    await renderWithProviders(<ConnectHome />);
    await fireEvent.press(screen.getByRole('button', { name: 'Cancel' }));
    expect(useHubs.getState().activeHubId).toBe('h2');
    expect(router.dismissTo).toHaveBeenCalledWith('/overview');
  });

  it('is translated', async () => {
    await renderWithProviders(<ConnectHome />, { language: 'zh-CN' });
    expect(screen.getByRole('button', { name: '扫描配对二维码' })).toBeOnTheScreen();
  });
});
