import { fireEvent, screen, waitFor } from '@testing-library/react-native';
import { Linking } from 'react-native';

import type { StatusPage } from '@/api/types';
import { resetTestState, seedHub, testQueryClient } from '@/test/fakeHub';
import { renderWithProviders } from '@/test/render';

import StatusPagesScreen from '../StatusPagesScreen';

const PAGE: StatusPage = {
  id: 1,
  slug: 'home',
  title: 'Home services',
  description: '',
  domain: '',
  published: true,
  items: [],
  theme: 'auto',
  created_at: 1,
  updated_at: 1,
};

function list(items: StatusPage[]) {
  return { body: { items, next_cursor: null } };
}

beforeEach(async () => {
  await resetTestState();
});

afterEach(() => {
  jest.restoreAllMocks();
});

describe('StatusPagesScreen', () => {
  it('opens a published page in the browser and leaves drafts closed', async () => {
    const openURL = jest.spyOn(Linking, 'openURL').mockResolvedValue(undefined);
    await seedHub({
      'GET /api/v1/status-pages': list([
        PAGE,
        { ...PAGE, id: 2, slug: 'draft', title: 'Draft page', published: false },
        { ...PAGE, id: 3, slug: 'lab', title: 'Lab', domain: 'status.example.org' },
      ]),
    });
    await renderWithProviders(<StatusPagesScreen />, { queryClient: testQueryClient() });
    expect(await screen.findByLabelText('Draft page, /status/draft, Draft')).toBeOnTheScreen();
    // Like the web panel, the row opens (and shows) the hub's /status/<slug>; the custom domain is extra information.
    expect(screen.getByLabelText('Lab, /status/lab · Custom domain status.example.org, Published')).toBeOnTheScreen();

    await fireEvent.press(screen.getByText('Home services'));
    expect(openURL).toHaveBeenLastCalledWith('https://mon.example.com/status/home');
    await fireEvent.press(screen.getByText('Lab'));
    expect(openURL).toHaveBeenLastCalledWith('https://mon.example.com/status/lab');
    await fireEvent.press(screen.getByText('Draft page'));
    expect(openURL).toHaveBeenCalledTimes(2);
  });

  it('says so when the browser cannot be opened, and clears it after a later open', async () => {
    const openURL = jest.spyOn(Linking, 'openURL').mockRejectedValueOnce(new Error('no browser'));
    await seedHub({ 'GET /api/v1/status-pages': list([PAGE]) });
    await renderWithProviders(<StatusPagesScreen />, { queryClient: testQueryClient() });
    await fireEvent.press(await screen.findByText('Home services'));
    expect(await screen.findByText('The browser could not be opened.')).toBeOnTheScreen();
    openURL.mockResolvedValueOnce(undefined);
    await fireEvent.press(screen.getByText('Home services'));
    await waitFor(() => expect(screen.queryByText('The browser could not be opened.')).toBeNull());
  });

  it('says when there are no pages', async () => {
    await seedHub({ 'GET /api/v1/status-pages': list([]) });
    await renderWithProviders(<StatusPagesScreen />, { queryClient: testQueryClient() });
    expect(await screen.findByText('No status pages')).toBeOnTheScreen();
  });

  it('explains missing permission', async () => {
    await seedHub(
      { 'GET /api/v1/status-pages': { status: 403, body: { error: { code: 'forbidden', message: 'x' } } } },
      { role: 'viewer' },
    );
    await renderWithProviders(<StatusPagesScreen />, { queryClient: testQueryClient() });
    expect(await screen.findByText('Only operators and administrators can see status pages.')).toBeOnTheScreen();
  });

  it('shows the hub reason for a 403 that is not about the role', async () => {
    await seedHub({
      'GET /api/v1/status-pages': {
        status: 403,
        body: { error: { code: 'password_change_required', message: 'x' } },
      },
    });
    await renderWithProviders(<StatusPagesScreen />, { queryClient: testQueryClient() });
    expect(await screen.findByText('Change your password in the web panel before signing in here.')).toBeOnTheScreen();
    expect(screen.queryByText('Only operators and administrators can see status pages.')).toBeNull();
  });

  it('offers a retry for other errors', async () => {
    const fake = await seedHub({ 'GET /api/v1/status-pages': { status: 503 } });
    await renderWithProviders(<StatusPagesScreen />, { queryClient: testQueryClient() });
    const retry = await screen.findByRole('button', { name: 'Try again' });
    fake.setRoute('GET /api/v1/status-pages', list([PAGE]));
    await fireEvent.press(retry);
    expect(await screen.findByText('Home services')).toBeOnTheScreen();
  });
});
