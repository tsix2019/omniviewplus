import { focusManager, onlineManager } from '@tanstack/react-query';
import * as Network from 'expo-network';
import { act, renderHook } from '@testing-library/react-native';
import { AppState, type AppStateStatus } from 'react-native';

import { installNetworkManagers, useOnline } from '../network';

type Listener = (state: { isConnected?: boolean }) => void;

describe('installNetworkManagers', () => {
  it('follows the network state and the app state, once however often it is called', async () => {
    const appStateListen = jest.spyOn(AppState, 'addEventListener');
    let resolveInitial: (state: { isConnected?: boolean }) => void = () => {};
    (Network.getNetworkStateAsync as jest.Mock).mockImplementationOnce(
      () => new Promise((resolve) => (resolveInitial = resolve)),
    );

    installNetworkManagers();
    installNetworkManagers();
    const unsubscribe = onlineManager.subscribe(() => {});
    expect(Network.addNetworkStateListener).toHaveBeenCalledTimes(1);
    const listener = (Network.addNetworkStateListener as jest.Mock).mock.calls[0][0] as Listener;

    listener({ isConnected: false });
    expect(onlineManager.isOnline()).toBe(false);

    // The first reading answers late: the newer event wins.
    resolveInitial({ isConnected: true });
    await Promise.resolve();
    await Promise.resolve();
    expect(onlineManager.isOnline()).toBe(false);

    listener({ isConnected: true });
    expect(onlineManager.isOnline()).toBe(true);

    // An unknown state counts as online so queries are not paused for nothing.
    listener({ isConnected: false });
    listener({});
    expect(onlineManager.isOnline()).toBe(true);
    unsubscribe();

    const changes = appStateListen.mock.calls.filter(([type]) => type === 'change');
    expect(changes).toHaveLength(1);
    const onChange = changes[0][1] as (status: AppStateStatus) => void;
    onChange('background');
    expect(focusManager.isFocused()).toBe(false);
    onChange('active');
    expect(focusManager.isFocused()).toBe(true);
    appStateListen.mockRestore();
  });
});

describe('useOnline', () => {
  it('re-renders with the online state TanStack Query holds', async () => {
    // Subscribing may start the expo-network listener again; keep its first
    // reading from landing in the middle of this test.
    (Network.getNetworkStateAsync as jest.Mock).mockImplementationOnce(() => new Promise(() => {}));
    const view = await renderHook(() => useOnline());
    await act(async () => onlineManager.setOnline(false));
    expect(view.result.current).toBe(false);
    await act(async () => onlineManager.setOnline(true));
    expect(view.result.current).toBe(true);
    await view.unmount();
  });
});
