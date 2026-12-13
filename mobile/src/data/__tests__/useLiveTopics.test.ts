import { act, renderHook } from '@testing-library/react-native';

import type { StreamEvent } from '@/api/stream';

import { useLiveTopics } from '../useLiveTopics';

jest.mock('expo-router', () => ({ useIsFocused: jest.fn(() => true) }));
jest.mock('@/api/useHubStream', () => ({ useHubStream: jest.fn(() => 'closed') }));

const { useIsFocused } = jest.requireMock('expo-router') as { useIsFocused: jest.Mock };
const { useHubStream } = jest.requireMock('@/api/useHubStream') as { useHubStream: jest.Mock };

let state = 'closed';

beforeEach(() => {
  state = 'closed';
  useIsFocused.mockReturnValue(true);
  useHubStream.mockImplementation(() => state);
});

type View = Awaited<ReturnType<typeof renderHook<string, unknown>>>;

async function step(view: View, ...states: string[]) {
  for (const next of states) {
    state = next;
    await act(async () => view.rerender({}));
  }
}

describe('useLiveTopics', () => {
  it('subscribes only while the screen is focused', async () => {
    const topics = ['overview'];
    const view = await renderHook(() => useLiveTopics(topics, jest.fn()));
    expect(useHubStream).toHaveBeenLastCalledWith(['overview'], expect.any(Function));

    useIsFocused.mockReturnValue(false);
    await view.rerender({});
    expect(useHubStream).toHaveBeenLastCalledWith([], expect.any(Function));
  });

  it('resyncs after every reconnect but not after the first connect', async () => {
    const onResync = jest.fn();
    const view = await renderHook(() => useLiveTopics(['alerts'], jest.fn(), onResync));

    await step(view, 'open');
    expect(onResync).not.toHaveBeenCalled();

    await step(view, 'reconnecting', 'open');
    expect(onResync).toHaveBeenCalledTimes(1);

    await step(view, 'closed', 'connecting', 'open');
    expect(onResync).toHaveBeenCalledTimes(2);
    expect(view.result.current).toBe('open');
  });

  it('resyncs when the first connection only opens after a backoff (429 too_many_streams, 5xx)', async () => {
    const onResync = jest.fn();
    const view = await renderHook(() => useLiveTopics(['alerts'], jest.fn(), onResync));
    await step(view, 'connecting', 'reconnecting', 'reconnecting', 'open');
    expect(onResync).toHaveBeenCalledTimes(1);
  });

  it('resyncs when the screen gets the focus back', async () => {
    const onResync = jest.fn();
    const view = await renderHook(() => useLiveTopics(['alerts'], jest.fn(), onResync));
    await step(view, 'connecting', 'open');
    expect(onResync).not.toHaveBeenCalled();

    useIsFocused.mockReturnValue(false);
    await step(view, 'closed');
    useIsFocused.mockReturnValue(true);
    await step(view, 'connecting', 'open');
    expect(onResync).toHaveBeenCalledTimes(1);
  });

  it('resyncs on the first connection of a screen that was mounted without the focus', async () => {
    const onResync = jest.fn();
    useIsFocused.mockReturnValue(false);
    const view = await renderHook(() => useLiveTopics(['alerts'], jest.fn(), onResync));
    useIsFocused.mockReturnValue(true);
    await step(view, 'connecting', 'open');
    expect(onResync).toHaveBeenCalledTimes(1);
  });

  it('resyncs when a stream that ended opens again later', async () => {
    const onResync = jest.fn();
    const view = await renderHook(() => useLiveTopics(['alerts'], jest.fn(), onResync));
    await step(view, 'connecting', 'closed', 'connecting', 'open');
    expect(onResync).toHaveBeenCalledTimes(1);
  });

  it('does not resync again while the stream stays open', async () => {
    const onResync = jest.fn();
    const view = await renderHook(() => useLiveTopics(['alerts'], jest.fn(), onResync));
    await step(view, 'open', 'reconnecting', 'open', 'open', 'open');
    expect(onResync).toHaveBeenCalledTimes(1);
  });

  it('uses the newest onResync', async () => {
    const first = jest.fn();
    const second = jest.fn();
    let current = first;
    const view = await renderHook(() => useLiveTopics(['alerts'], jest.fn(), current));
    await step(view, 'open');
    current = second;
    await step(view, 'reconnecting', 'open');
    expect(first).not.toHaveBeenCalled();
    expect(second).toHaveBeenCalledTimes(1);
  });

  it('hands events to the newest handler and keeps a throwing handler away from the stream', async () => {
    const error = jest.spyOn(console, 'error').mockImplementation(() => undefined);
    const warn = jest.spyOn(console, 'warn').mockImplementation(() => undefined);
    const log = jest.spyOn(console, 'log').mockImplementation(() => undefined);
    const seen: StreamEvent[] = [];
    let handler = (event: StreamEvent) => {
      seen.push(event);
    };
    const view = await renderHook(() => useLiveTopics(['overview'], handler));
    const deliver = useHubStream.mock.lastCall?.[1] as (event: StreamEvent) => void;

    deliver({ event: 'device.status', data: { id: 1, online: true, last_seen: 2 } });
    expect(seen).toHaveLength(1);

    handler = () => {
      throw new Error('bad merge');
    };
    await view.rerender({});
    const latest = useHubStream.mock.lastCall?.[1] as (event: StreamEvent) => void;
    expect(() => latest({ event: 'device.status', data: { secret: 'payload-text' } })).not.toThrow();
    expect(seen).toHaveLength(1);

    for (const spy of [error, warn, log]) {
      expect(JSON.stringify(spy.mock.calls)).not.toContain('payload-text');
    }
    error.mockRestore();
    warn.mockRestore();
    log.mockRestore();
  });
});
