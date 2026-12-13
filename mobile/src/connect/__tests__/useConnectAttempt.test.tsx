import { act, renderHook } from '@testing-library/react-native';

import { ApiError } from '@/api/errors';

import type { ConnectResult } from '../actions';
import { useConnectAttempt } from '../useConnectAttempt';

jest.mock('expo-router', () => ({
  router: { push: jest.fn(), replace: jest.fn(), dismissTo: jest.fn(), back: jest.fn() },
}));

const { router } = jest.requireMock('expo-router') as { router: Record<'dismissTo', jest.Mock> };

function result(outcome: 'revoked' | 'no_session' | 'failed'): ConnectResult {
  return { hub: { id: 'h1' }, revoke: { outcome, error: null } } as unknown as ConnectResult;
}

const LOCKED = new ApiError({ kind: 'http', status: 429, code: 'locked', retryAfter: 120 });

afterEach(() => {
  jest.useRealTimers();
});

describe('useConnectAttempt', () => {
  it('runs one attempt at a time', async () => {
    let resolve: (value: ConnectResult) => void = () => {};
    const action = jest.fn(() => new Promise<ConnectResult>((r) => (resolve = r)));
    const { result: hook } = await renderHook(() => useConnectAttempt());
    let first: Promise<unknown> = Promise.resolve();
    await act(async () => {
      first = hook.current.run('pair', action);
    });
    expect(hook.current.busy).toBe(true);
    await act(async () => {
      await hook.current.run('pair', action);
    });
    expect(action).toHaveBeenCalledTimes(1);
    await act(async () => {
      resolve(result('no_session'));
      await first;
    });
    expect(hook.current.busy).toBe(false);
    expect(router.dismissTo).toHaveBeenCalledWith('/overview');
  });

  it('keeps the revoke failure on screen instead of leaving', async () => {
    const { result: hook } = await renderHook(() => useConnectAttempt());
    await act(async () => {
      await hook.current.run('pair', async () => result('failed'));
    });
    expect(hook.current.revokeFailed).toBe(true);
    expect(router.dismissTo).not.toHaveBeenCalled();
  });

  it('hands the result to onConnected when given', async () => {
    const onConnected = jest.fn();
    const { result: hook } = await renderHook(() => useConnectAttempt({ onConnected }));
    await act(async () => {
      await hook.current.run('pair', async () => result('failed'));
    });
    expect(onConnected).toHaveBeenCalledWith(result('failed'));
    expect(hook.current.revokeFailed).toBe(false);
    expect(router.dismissTo).not.toHaveBeenCalled();
  });

  it('blocks only the mode that has to wait, and keeps its message until the wait is over', async () => {
    jest.useFakeTimers();
    const { result: hook } = await renderHook(() => useConnectAttempt());
    await act(async () => {
      await hook.current.run('login', async () => {
        throw LOCKED;
      });
    });
    expect(hook.current.errorFor('login')).toEqual({ key: 'errors.locked', params: { seconds: 120, minutes: 2 } });
    expect(hook.current.errorFor('pair')).toBeNull();
    expect(hook.current.isWaiting('login')).toBe(true);
    expect(hook.current.isWaiting('pair')).toBe(false);

    await act(async () => hook.current.clearError('login'));
    expect(hook.current.errorFor('login')).not.toBeNull();

    const blockedAction = jest.fn(async () => result('no_session'));
    await act(async () => {
      await hook.current.run('login', blockedAction);
    });
    expect(blockedAction).not.toHaveBeenCalled();

    await act(async () => {
      jest.advanceTimersByTime(120_000);
    });
    expect(hook.current.isWaiting('login')).toBe(false);
    await act(async () => hook.current.clearError('login'));
    expect(hook.current.errorFor('login')).toBeNull();
  });

  it('cancels a running wait when the screen goes away', async () => {
    const setTimer = jest.spyOn(global, 'setTimeout');
    const clearTimer = jest.spyOn(global, 'clearTimeout');
    const { result: hook, unmount } = await renderHook(() => useConnectAttempt());
    await act(async () => {
      await hook.current.run('login', async () => {
        throw LOCKED;
      });
    });
    const index = setTimer.mock.calls.findIndex((call) => call[1] === 120_000);
    expect(index).toBeGreaterThanOrEqual(0);
    const timer = setTimer.mock.results[index].value;
    expect(clearTimer).not.toHaveBeenCalledWith(timer);
    await unmount();
    expect(clearTimer).toHaveBeenCalledWith(timer);
    setTimer.mockRestore();
    clearTimer.mockRestore();
  });
});
