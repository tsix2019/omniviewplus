import { act, renderHook } from '@testing-library/react-native';
import { AppState, type AppStateStatus } from 'react-native';

import { useHubs } from '@/stores/hubs';
import { hubRecord, mobileToken, newHub, resetStores } from '@/test/fixtures';

import { openHubStream } from '../stream';
import { streamUrl, useHubStream } from '../useHubStream';

jest.mock('../stream', () => ({
  openHubStream: jest.fn(),
}));

const openMock = openHubStream as jest.Mock;
const closeMock = jest.fn();
let appStateListener: ((next: AppStateStatus) => void) | null = null;

function setAppState(state: string) {
  Object.defineProperty(AppState, 'currentState', { value: state, configurable: true, writable: true });
}

beforeEach(async () => {
  await resetStores();
  openMock.mockReset();
  openMock.mockReturnValue({ close: closeMock });
  appStateListener = null;
  setAppState('active');
  jest.spyOn(AppState, 'addEventListener').mockImplementation((_type, listener) => {
    appStateListener = listener as (next: AppStateStatus) => void;
    return { remove: jest.fn() } as never;
  });
});

afterEach(() => {
  jest.restoreAllMocks();
});

async function addHub(fill = 'a') {
  return useHubs.getState().addHub(newHub('https://mon.example.com', fill));
}

function options(call: number) {
  return openMock.mock.calls[call][0];
}

describe('streamUrl', () => {
  it('joins the topics', () => {
    expect(streamUrl('https://mon.example.com', ['overview', 'device:12'])).toBe(
      'https://mon.example.com/api/v1/stream?topics=overview%2Cdevice%3A12',
    );
  });
});

describe('useHubStream', () => {
  it('does not connect without a hub or without topics', async () => {
    const withoutHub = await renderHook(() => useHubStream(['overview'], jest.fn()));
    expect(openMock).not.toHaveBeenCalled();
    // Still mounted, it would connect as soon as a hub is added.
    await withoutHub.unmount();

    await addHub();
    await renderHook(() => useHubStream([], jest.fn()));
    expect(openMock).not.toHaveBeenCalled();
  });

  it('does not connect to a signed-out hub', async () => {
    const hub = await addHub();
    await useHubs.getState().signOutHub(hub.id);
    await renderHook(() => useHubStream(['overview'], jest.fn()));
    expect(openMock).not.toHaveBeenCalled();
  });

  it('connects in the foreground with the hub token', async () => {
    await addHub();
    const onEvent = jest.fn();
    await renderHook(() => useHubStream(['overview', 'alerts'], onEvent));

    expect(openMock).toHaveBeenCalledTimes(1);
    expect(options(0).url).toBe('https://mon.example.com/api/v1/stream?topics=overview%2Calerts');
    expect(await options(0).getToken()).toBe(mobileToken('a'));

    options(0).onEvent({ event: 'device.status', data: { id: 1 } });
    expect(onEvent).toHaveBeenCalledWith({ event: 'device.status', data: { id: 1 } });
  });

  it('waits for the foreground when it starts in the background', async () => {
    setAppState('background');
    await addHub();
    await renderHook(() => useHubStream(['overview'], jest.fn()));
    expect(openMock).not.toHaveBeenCalled();

    await act(async () => appStateListener?.('active'));
    expect(openMock).toHaveBeenCalledTimes(1);
  });

  it('disconnects in the background and reconnects in the foreground', async () => {
    await addHub();
    await renderHook(() => useHubStream(['overview'], jest.fn()));
    expect(openMock).toHaveBeenCalledTimes(1);

    await act(async () => appStateListener?.('inactive'));
    expect(closeMock).not.toHaveBeenCalled();

    await act(async () => appStateListener?.('background'));
    expect(closeMock).toHaveBeenCalledTimes(1);

    await act(async () => appStateListener?.('active'));
    expect(openMock).toHaveBeenCalledTimes(2);
  });

  it('closes on unmount', async () => {
    await addHub();
    const view = await renderHook(() => useHubStream(['overview'], jest.fn()));
    await view.unmount();
    expect(closeMock).toHaveBeenCalledTimes(1);
  });

  it('signs the hub out when the stream reports 401 for its token', async () => {
    const hub = await addHub();
    await renderHook(() => useHubStream(['overview'], jest.fn()));
    await act(async () => options(0).onUnauthorized(mobileToken('a')));
    expect(useHubs.getState().hubs.find((h) => h.id === hub.id)?.signedOut).toBe(true);
  });

  // Review M1: the stream ends on any 401, so reconnect with the current token.
  it('reconnects after a 401 for the token of an earlier session', async () => {
    const hub = await addHub('a');
    await renderHook(() => useHubStream(['overview'], jest.fn()));
    await addHub('b');
    await act(async () => options(0).onUnauthorized(mobileToken('a')));

    expect(useHubs.getState().hubs.find((h) => h.id === hub.id)?.signedOut).toBe(false);
    expect(closeMock).toHaveBeenCalledTimes(1);
    expect(openMock).toHaveBeenCalledTimes(2);
    expect(await options(1).getToken()).toBe(mobileToken('b'));
  });

  it('does not reconnect after an ignored 401 once unmounted', async () => {
    await addHub('a');
    const view = await renderHook(() => useHubStream(['overview'], jest.fn()));
    await addHub('b');
    const onUnauthorized = options(0).onUnauthorized;
    await view.unmount();
    await act(async () => onUnauthorized(mobileToken('a')));
    expect(openMock).toHaveBeenCalledTimes(1);
  });

  it('does not reconnect after the 401 signed the hub out', async () => {
    await addHub('a');
    await renderHook(() => useHubStream(['overview'], jest.fn()));
    await act(async () => options(0).onUnauthorized(mobileToken('a')));
    expect(openMock).toHaveBeenCalledTimes(1);
  });

  // Review I1.
  it('signs out a signed-in hub whose token is missing', async () => {
    useHubs.setState({ hubs: [hubRecord('h1')], activeHubId: 'h1' });
    await renderHook(() => useHubStream(['overview'], jest.fn()));
    await act(async () => {
      expect(await options(0).getToken()).toBeNull();
    });
    expect(useHubs.getState().hubs[0].signedOut).toBe(true);
  });

  // p4-03 Tasks 4-5 review N1: a stream belongs to the session that opened it.
  it('reopens when the hub is signed in as another user', async () => {
    const hub = await addHub('a');
    const onEvent = jest.fn();
    await renderHook(() => useHubStream(['overview'], onEvent));
    const first = options(0);

    await act(async () => {
      await useHubs.getState().addHub({
        ...newHub('https://mon.example.com', 'b'),
        user: { id: 2, username: 'ops', role: 'viewer' },
      });
    });
    expect(useHubs.getState().hubs.find((h) => h.id === hub.id)?.user.id).toBe(2);
    expect(closeMock).toHaveBeenCalledTimes(1);
    expect(openMock).toHaveBeenCalledTimes(2);
    expect(await options(1).getToken()).toBe(mobileToken('b'));

    // An event the old session's stream still delivers never reaches the new owner.
    first.onEvent({ event: 'device.status', data: { id: 1 } });
    expect(onEvent).not.toHaveBeenCalled();
    options(1).onEvent({ event: 'device.status', data: { id: 2 } });
    expect(onEvent).toHaveBeenCalledWith({ event: 'device.status', data: { id: 2 } });
  });

  it('reopens when the hub at the same address is a new install', async () => {
    const hub = await addHub('a');
    const onEvent = jest.fn();
    await renderHook(() => useHubStream(['overview'], onEvent));
    const first = options(0);

    await act(async () => useHubs.getState().updateHub(hub.id, { instanceId: 'e'.repeat(32) }));
    expect(closeMock).toHaveBeenCalledTimes(1);
    expect(openMock).toHaveBeenCalledTimes(2);
    first.onEvent({ event: 'device.status', data: { id: 1 } });
    expect(onEvent).not.toHaveBeenCalled();
  });

  it('drops events once the owner changed, before the stream is reopened', async () => {
    const hub = await addHub('a');
    const onEvent = jest.fn();
    await renderHook(() => useHubStream(['overview'], onEvent));
    // Store changed, React has not re-rendered yet.
    useHubs.setState({
      hubs: useHubs.getState().hubs.map((h) => (h.id === hub.id ? { ...h, user: { ...h.user, id: 9 } } : h)),
    });
    options(0).onEvent({ event: 'device.status', data: { id: 1 } });
    expect(onEvent).not.toHaveBeenCalled();
  });

  it('keeps the stream when nothing about the owner changes', async () => {
    const hub = await addHub('a');
    await renderHook(() => useHubStream(['overview'], jest.fn()));
    await act(async () => useHubs.getState().updateHub(hub.id, { name: 'Renamed', version: '0.6.1' }));
    expect(closeMock).not.toHaveBeenCalled();
    expect(openMock).toHaveBeenCalledTimes(1);
  });

  it('reports the connection state', async () => {
    await addHub();
    const view = await renderHook(() => useHubStream(['overview'], jest.fn()));
    expect(view.result.current).toBe('closed');
    await act(async () => options(0).onState('open'));
    expect(view.result.current).toBe('open');
  });

  it('ignores state changes from a stream it already closed', async () => {
    await addHub();
    const view = await renderHook(() => useHubStream(['overview'], jest.fn()));
    await act(async () => options(0).onState('open'));

    await act(async () => appStateListener?.('background'));
    expect(view.result.current).toBe('closed');
    await act(async () => appStateListener?.('active'));
    await act(async () => options(1).onState('open'));
    // The first stream finishes shutting down only now.
    await act(async () => options(0).onState('closed'));

    expect(view.result.current).toBe('open');
  });
});
