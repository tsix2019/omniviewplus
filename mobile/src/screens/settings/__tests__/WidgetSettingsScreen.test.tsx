import { fireEvent, screen } from '@testing-library/react-native';

import { useOverview } from '@/data/overview';
import { __resetHubsForTests, useHubs } from '@/stores/hubs';
import { __resetPrefsForTests, usePrefs } from '@/stores/prefs';
import { hubRecord } from '@/test/fixtures';
import { renderWithProviders } from '@/test/render';
import { refreshWidgets } from '@/widgets/refresh';

import WidgetSettingsScreen from '../WidgetSettingsScreen';

jest.mock('@/widgets/refresh', () => ({
  ...jest.requireActual('@/widgets/refresh'),
  refreshWidgets: jest.fn(async () => 'ok'),
}));
jest.mock('@/data/overview', () => ({ useOverview: jest.fn() }));

type OverviewResult = ReturnType<typeof useOverview>;

function overview(result: Partial<{ data: unknown; isError: boolean; isPending: boolean }>): OverviewResult {
  return { data: undefined, isError: false, isPending: false, ...result } as unknown as OverviewResult;
}

const FIVE = overview({
  data: { summary: {}, groups: [], devices: [1, 2, 3, 4, 5].map((id) => ({ id, name: `dev${id}` })) },
});

beforeEach(() => {
  jest.clearAllMocks();
  __resetHubsForTests();
  __resetPrefsForTests();
  useHubs.setState({ hubs: [{ ...hubRecord('h1'), name: 'One' }], activeHubId: 'h1' });
  jest.mocked(useOverview).mockReturnValue(FIVE);
});

describe('WidgetSettingsScreen', () => {
  it('names the server the widgets follow', async () => {
    await renderWithProviders(<WidgetSettingsScreen />, { language: 'en' });
    expect(screen.getByText('Widgets show the server selected in the app: One.')).toBeOnTheScreen();
    expect(screen.getByText(/To add a widget, touch and hold the home screen/)).toBeOnTheScreen();
  });

  it('turns background updates on and off (review M4)', async () => {
    await renderWithProviders(<WidgetSettingsScreen />, { language: 'en' });
    const toggle = screen.getByRole('switch', { name: 'Update widgets in the background' });
    expect(toggle.props.value).toBe(false);
    await fireEvent(toggle, 'valueChange', true);
    expect(usePrefs.getState().widgetBackgroundRefresh).toBe(true);
    await fireEvent(toggle, 'valueChange', false);
    expect(usePrefs.getState().widgetBackgroundRefresh).toBe(false);
  });

  it('lets the user pick up to four devices of that server', async () => {
    await renderWithProviders(<WidgetSettingsScreen />, { language: 'en' });
    for (const n of [1, 2, 3, 4]) await fireEvent.press(screen.getByText(`dev${n}`));
    expect(usePrefs.getState().widgetDevices).toEqual({ h1: [1, 2, 3, 4] });
    expect(screen.getAllByText('Selected')).toHaveLength(4);
    await fireEvent.press(screen.getByText('dev5'));
    expect(usePrefs.getState().widgetDevices).toEqual({ h1: [1, 2, 3, 4] });
    expect(screen.getByText('You can choose up to 4 devices.')).toBeOnTheScreen();
    // Removing one makes room again; the warning goes away.
    await fireEvent.press(screen.getByText('dev2'));
    expect(usePrefs.getState().widgetDevices).toEqual({ h1: [1, 3, 4] });
    expect(screen.queryByText('You can choose up to 4 devices.')).toBeNull();
    // The widget watcher (watchWidgets) redraws and refreshes on the change; the page does not add a second fetch.
    expect(refreshWidgets).not.toHaveBeenCalled();
  });

  it('lists chosen devices the server no longer has, so they can be removed', async () => {
    usePrefs.setState({ widgetDevices: { h1: [9, 1] } });
    await renderWithProviders(<WidgetSettingsScreen />, { language: 'en' });
    await fireEvent.press(screen.getByText('Device 9 (no longer on the server)'));
    expect(usePrefs.getState().widgetDevices).toEqual({ h1: [1] });
  });

  it('keeps the choice of each server apart', async () => {
    usePrefs.setState({ widgetDevices: { other: [1, 2] } });
    await renderWithProviders(<WidgetSettingsScreen />, { language: 'en' });
    expect(screen.queryAllByText('Selected')).toEqual([]);
  });

  it('says when the device list cannot be loaded', async () => {
    jest.mocked(useOverview).mockReturnValue(overview({ isError: true }));
    await renderWithProviders(<WidgetSettingsScreen />, { language: 'en' });
    expect(screen.getByText('Could not load the device list.')).toBeOnTheScreen();
  });

  it('asks to add a server first', async () => {
    useHubs.setState({ hubs: [], activeHubId: null });
    await renderWithProviders(<WidgetSettingsScreen />, { language: 'en' });
    expect(screen.getByText('Add a server first.')).toBeOnTheScreen();
    expect(screen.queryByText('dev1')).toBeNull();
  });

  it('offers no device choice for a signed-out server', async () => {
    useHubs.setState({ hubs: [{ ...hubRecord('h1', true), name: 'One' }], activeHubId: 'h1' });
    await renderWithProviders(<WidgetSettingsScreen />, { language: 'en' });
    expect(screen.getByText(/You are signed out of this server/)).toBeOnTheScreen();
    expect(screen.queryByText('dev1')).toBeNull();
  });

  it('refreshes on request, past the automatic-refresh throttle', async () => {
    await renderWithProviders(<WidgetSettingsScreen />, { language: 'en' });
    await fireEvent.press(screen.getByText('Refresh widgets now'));
    expect(refreshWidgets).toHaveBeenCalledWith(undefined, { force: true });
    expect(await screen.findByText(/^Widgets updated at \d\d:\d\d\.$/)).toBeOnTheScreen();
  });

  it('says when the refresh failed', async () => {
    jest.mocked(refreshWidgets).mockResolvedValueOnce('error');
    await renderWithProviders(<WidgetSettingsScreen />, { language: 'en' });
    await fireEvent.press(screen.getByText('Refresh widgets now'));
    expect(await screen.findByText('Could not reach the server; the widgets keep their last data.')).toBeOnTheScreen();
  });

  it('is translated', async () => {
    await renderWithProviders(<WidgetSettingsScreen />, { language: 'zh-CN' });
    expect(screen.getByText('小组件显示 App 中当前选中的服务端：One。')).toBeOnTheScreen();
    expect(screen.getByText('立即刷新小组件')).toBeOnTheScreen();
  });
});
