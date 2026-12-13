import { act, fireEvent, screen, waitFor } from '@testing-library/react-native';
import { AccessibilityInfo, Alert, type AlertButton } from 'react-native';

import * as session from '@/api/session';
import { __resetLockForTests, useLock } from '@/security/lockStore';
import { useHubs } from '@/stores/hubs';
import { useLockMirror } from '@/stores/lockMirror';
import { usePrefs } from '@/stores/prefs';
import { resetTestState, seedHub } from '@/test/fakeHub';
import { renderWithProviders } from '@/test/render';

import HubsScreen from '../HubsScreen';
import { removeHubEverywhere } from '../hubActions';

jest.mock('expo-router', () => ({ router: { push: jest.fn(), dismissTo: jest.fn(), replace: jest.fn() } }));

const { router } = jest.requireMock('expo-router') as { router: Record<'push' | 'dismissTo', jest.Mock> };

const REVOKE_TITLE = 'Revoke this phone in the web panel';
const REVOKE_MESSAGE =
  'The server was removed from this phone, but it could not be told to sign this phone out. Revoke this phone in the web panel (Account → Phones) so it can no longer sign in.';

async function twoHubs(deleteStatus = 204) {
  await seedHub({}, { baseUrl: 'https://a.example.com', name: 'Alpha' });
  return seedHub(
    { 'DELETE /api/v1/mobile/self': { status: deleteStatus } },
    { baseUrl: 'https://b.example.com', name: 'Beta' },
  );
}

type AlertCall = [string, string | undefined, AlertButton[] | undefined];

/** Answers every dialog with the button of `style` (the confirmation) and records the calls. */
function answerDialogs(style: AlertButton['style'] | null): jest.SpyInstance {
  return jest.spyOn(Alert, 'alert').mockImplementation((_title, _message, buttons) => {
    if (style) buttons?.find((b) => b.style === style)?.onPress?.();
  });
}

function names(): string[] {
  return useHubs.getState().hubs.map((h) => h.name);
}

beforeEach(async () => {
  await resetTestState();
  __resetLockForTests();
});

afterEach(() => {
  jest.restoreAllMocks();
});

describe('HubsScreen', () => {
  it('marks the current hub and switches to another one', async () => {
    await twoHubs();
    await renderWithProviders(<HubsScreen />);
    expect(screen.getByLabelText('Beta, https://b.example.com, Current')).toBeOnTheScreen();
    await fireEvent.press(screen.getByLabelText('Alpha, https://a.example.com'));
    const { hubs, activeHubId } = useHubs.getState();
    expect(hubs.find((h) => h.id === activeHubId)?.name).toBe('Alpha');
    expect(router.dismissTo).toHaveBeenCalledWith('/overview');
  });

  it('sends a signed-out hub to the add-server flow instead of switching to it', async () => {
    const fake = await twoHubs();
    await useHubs.getState().signOutHub(fake.hub.id);
    await renderWithProviders(<HubsScreen />);
    await fireEvent.press(screen.getByLabelText('Beta, https://b.example.com, Signed out'));
    expect(router.push).toHaveBeenCalledWith('/connect');
    expect(router.dismissTo).not.toHaveBeenCalled();
  });

  it('removes a hub after confirmation and signs the phone out there', async () => {
    const fake = await twoHubs();
    const dialogs = answerDialogs('destructive');
    await renderWithProviders(<HubsScreen />);
    await fireEvent.press(screen.getByLabelText('Remove Beta'));
    await waitFor(() => expect(names()).toEqual(['Alpha']));
    expect(fake.requests.filter((r) => r.method === 'DELETE' && r.path === '/api/v1/mobile/self')).toHaveLength(1);
    // Only the confirmation: the hub confirmed the revoke.
    expect(dialogs).toHaveBeenCalledTimes(1);
    expect(screen.queryByText('Beta')).toBeNull();
  });

  it('keeps the confirmation free of the hub name and address: it stays above the app lock', async () => {
    await twoHubs();
    const dialogs = answerDialogs(null);
    await renderWithProviders(<HubsScreen />);
    await fireEvent.press(screen.getByLabelText('Remove Beta'));
    const [title, message, buttons] = dialogs.mock.calls[0] as AlertCall;
    expect(title).toBe('Remove this server?');
    expect(message).toBe('This phone is signed out of the server and its cached data is deleted.');
    expect(`${title} ${message}`).not.toMatch(/Beta|example\.com/);
    expect(buttons?.map((b) => [b.text, b.style])).toEqual([
      ['Cancel', 'cancel'],
      ['Remove', 'destructive'],
    ]);
    // Cancelling keeps the hub.
    buttons?.find((b) => b.style === 'cancel')?.onPress?.();
    expect(names()).toEqual(['Alpha', 'Beta']);
  });

  it('ignores a confirmation pressed while the app lock covers the screen', async () => {
    const fake = await twoHubs();
    const dialogs = answerDialogs(null);
    await renderWithProviders(<HubsScreen />);
    await fireEvent.press(screen.getByLabelText('Remove Beta'));
    const [, , buttons] = dialogs.mock.calls[0] as AlertCall;

    const forget = jest.spyOn(session, 'forgetHub');
    usePrefs.getState().setBiometricLock(true);
    useLock.getState().lock();
    await act(async () => {
      buttons?.find((b) => b.style === 'destructive')?.onPress?.();
    });
    expect(forget).not.toHaveBeenCalled();
    expect(fake.requests).toEqual([]);
    expect(names()).toEqual(['Alpha', 'Beta']);
    expect(screen.queryByText('Removing…')).toBeNull();
  });

  // Task 14 re-review I-A: the lock is on if either record says so (P4-q).
  it('ignores a confirmation pressed while locked with damaged preferences and the secure-storage mirror on', async () => {
    const fake = await twoHubs();
    const dialogs = answerDialogs(null);
    await renderWithProviders(<HubsScreen />);
    await fireEvent.press(screen.getByLabelText('Remove Beta'));
    const [, , buttons] = dialogs.mock.calls[0] as AlertCall;

    const forget = jest.spyOn(session, 'forgetHub');
    // Damaged preferences read as the default: off. The mirror still says on.
    expect(usePrefs.getState().biometricLock).toBe(false);
    useLockMirror.setState({ loaded: true, enabled: true });
    useLock.getState().lock();
    await act(async () => {
      buttons?.find((b) => b.style === 'destructive')?.onPress?.();
    });
    expect(forget).not.toHaveBeenCalled();
    expect(fake.requests).toEqual([]);
    expect(names()).toEqual(['Alpha', 'Beta']);
  });

  it('ignores a confirmation pressed while the privacy cover is up', async () => {
    const fake = await twoHubs();
    const dialogs = answerDialogs(null);
    await renderWithProviders(<HubsScreen />);
    await fireEvent.press(screen.getByLabelText('Remove Beta'));
    const [, , buttons] = dialogs.mock.calls[0] as AlertCall;

    usePrefs.getState().setBiometricLock(true);
    useLock.getState().unlock();
    useLock.getState().markBackground({ wall: 1, elapsed: 1 });
    await act(async () => {
      buttons?.find((b) => b.style === 'destructive')?.onPress?.();
    });
    expect(fake.requests).toEqual([]);
    expect(names()).toEqual(['Alpha', 'Beta']);
  });

  it('tells the user to revoke the phone in the web panel when the hub could not be told', async () => {
    const fake = await twoHubs(503);
    const dialogs = answerDialogs('destructive');
    await renderWithProviders(<HubsScreen />);
    await fireEvent.press(screen.getByLabelText('Remove Beta'));
    await waitFor(() => expect(dialogs).toHaveBeenCalledTimes(2));
    expect(names()).toEqual(['Alpha']);
    expect(fake.requests.some((r) => r.method === 'DELETE')).toBe(true);
    const [title, message] = dialogs.mock.calls[1] as AlertCall;
    expect(title).toBe(REVOKE_TITLE);
    expect(message).toBe(REVOKE_MESSAGE);
  });

  it('says the same when the phone could not even read its token (error null), in Chinese too', async () => {
    await twoHubs();
    const forget = jest.spyOn(session, 'forgetHub').mockImplementation(async (id) => {
      await useHubs.getState().removeHub(id);
      return { outcome: 'failed', error: null };
    });
    const dialogs = answerDialogs('destructive');
    await renderWithProviders(<HubsScreen />, { language: 'zh-CN' });
    await fireEvent.press(screen.getByLabelText('移除 Beta'));
    await waitFor(() => expect(dialogs).toHaveBeenCalledTimes(2));
    expect(forget).toHaveBeenCalledTimes(1);
    expect(dialogs.mock.calls[0][0]).toBe('移除这个服务端？');
    expect(dialogs.mock.calls[1].slice(0, 2)).toEqual([
      '请在网页面板中吊销这台手机',
      '已从这台手机移除该服务端，但未能通知服务端结束这台手机的会话。请在网页面板「账户 → 手机设备」中吊销这台手机，使其无法再登录。',
    ]);
  });

  it('hints gently at the Phones list when the phone held no token for a signed-in hub', async () => {
    await twoHubs();
    jest.spyOn(session, 'forgetHub').mockImplementation(async (id) => {
      await useHubs.getState().removeHub(id);
      return { outcome: 'no_session', error: null };
    });
    const dialogs = answerDialogs('destructive');
    await renderWithProviders(<HubsScreen />);
    await fireEvent.press(screen.getByLabelText('Remove Beta'));
    await waitFor(() => expect(dialogs).toHaveBeenCalledTimes(2));
    expect(dialogs.mock.calls[1].slice(0, 2)).toEqual([
      'Server removed',
      'This phone had no saved sign-in for that server, so it could not sign out there. If the phone still appears in the web panel under Account → Phones, revoke it there.',
    ]);
  });

  it('gives the same hint in Chinese', async () => {
    await twoHubs();
    jest.spyOn(session, 'forgetHub').mockImplementation(async (id) => {
      await useHubs.getState().removeHub(id);
      return { outcome: 'no_session', error: null };
    });
    const dialogs = answerDialogs('destructive');
    await renderWithProviders(<HubsScreen />, { language: 'zh-CN' });
    await fireEvent.press(screen.getByLabelText('移除 Beta'));
    await waitFor(() => expect(dialogs).toHaveBeenCalledTimes(2));
    expect(dialogs.mock.calls[1].slice(0, 2)).toEqual([
      '已移除服务端',
      '这台手机没有保存该服务端的登录信息，因此无法在服务端退出。如果网页面板「账户 → 手机设备」中仍有这台手机，请在那里吊销。',
    ]);
  });

  it('removes a signed-out hub without any further dialog: the hub already ended the session', async () => {
    const fake = await twoHubs();
    await useHubs.getState().signOutHub(fake.hub.id);
    const dialogs = answerDialogs('destructive');
    await renderWithProviders(<HubsScreen />);
    await fireEvent.press(screen.getByLabelText('Remove Beta'));
    await waitFor(() => expect(names()).toEqual(['Alpha']));
    expect(dialogs).toHaveBeenCalledTimes(1);
    expect(fake.requests).toEqual([]);
  });

  it('names the hub while removing it and announces the removal', async () => {
    const fake = await twoHubs();
    const announce = jest.spyOn(AccessibilityInfo, 'announceForAccessibility').mockImplementation(() => undefined);
    let answer: () => void = () => undefined;
    const gate = new Promise<void>((resolve) => {
      answer = resolve;
    });
    const realFetch = fake.fetch.getMockImplementation()!;
    fake.fetch.mockImplementation(async (...args: Parameters<typeof realFetch>) => {
      await gate;
      return realFetch(...args);
    });
    answerDialogs('destructive');
    await renderWithProviders(<HubsScreen />);
    await fireEvent.press(screen.getByLabelText('Remove Beta'));
    expect(await screen.findByLabelText('Removing Beta…')).toBeOnTheScreen();
    expect(announce).not.toHaveBeenCalled();
    answer();
    await waitFor(() => expect(announce).toHaveBeenCalledWith('Removed Beta'));
  });

  it('describes the current hub as opening its overview, the others as switching', async () => {
    await twoHubs();
    await renderWithProviders(<HubsScreen />);
    expect(screen.getByLabelText('Beta, https://b.example.com, Current')).toHaveProp(
      'accessibilityHint',
      'Opens the overview of this server',
    );
    expect(screen.getByLabelText('Alpha, https://a.example.com')).toHaveProp(
      'accessibilityHint',
      'Switches to this server',
    );
  });

  it('removes a hub only once while the hub is being asked', async () => {
    const fake = await twoHubs();
    let answer: () => void = () => undefined;
    fake.setRoute('DELETE /api/v1/mobile/self', () => ({ status: 204 }));
    const gate = new Promise<void>((resolve) => {
      answer = resolve;
    });
    const realFetch = fake.fetch.getMockImplementation()!;
    fake.fetch.mockImplementation(async (...args: Parameters<typeof realFetch>) => {
      await gate;
      return realFetch(...args);
    });
    answerDialogs('destructive');
    await renderWithProviders(<HubsScreen />);
    await fireEvent.press(screen.getByLabelText('Remove Beta'));
    expect(await screen.findByText('Removing…')).toBeOnTheScreen();
    expect(screen.queryByLabelText('Remove Beta')).toBeNull();
    answer();
    await waitFor(() => expect(names()).toEqual(['Alpha']));
    expect(fake.requests.filter((r) => r.method === 'DELETE')).toHaveLength(1);
  });

  it('adds a hub', async () => {
    await twoHubs();
    await renderWithProviders(<HubsScreen />);
    await fireEvent.press(screen.getByRole('button', { name: 'Add a server' }));
    expect(router.push).toHaveBeenCalledWith('/connect');
  });
});

describe('removeHubEverywhere', () => {
  it('removes the hub even when the hub cannot be reached, and says so', async () => {
    const fake = await seedHub({ 'DELETE /api/v1/mobile/self': { status: 503 } });
    const result = await removeHubEverywhere(fake.hub);
    expect(result.outcome).toBe('failed');
    expect(useHubs.getState().hubs).toEqual([]);
  });

  it('does not call a hub that already signed the phone out', async () => {
    const fake = await seedHub();
    await useHubs.getState().signOutHub(fake.hub.id);
    const result = await removeHubEverywhere(useHubs.getState().hubs[0]);
    expect(result.outcome).toBe('no_session');
    expect(fake.requests).toEqual([]);
    expect(useHubs.getState().hubs).toEqual([]);
  });
});
