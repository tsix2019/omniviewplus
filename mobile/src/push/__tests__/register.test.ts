import * as Notifications from 'expo-notifications';

import { createApiClient, TOKEN_READ_TIMEOUT_MS, type ApiClient, type FetchLike } from '@/api/client';
import { ApiError } from '@/api/errors';
import { __resetLockForTests, useLock } from '@/security/lockStore';
import { useHubs, type HubRecord } from '@/stores/hubs';
import { usePrefs } from '@/stores/prefs';
import { resetStores } from '@/test/fixtures';

import type { NativePushToken } from '../nativeToken';
import {
  changePushPreferences,
  defaultPushDeps,
  NATIVE_TIMEOUT_MS,
  disablePush,
  enablePush,
  notePushSession,
  notificationPermission,
  pushBody,
  pushOffered,
  refreshPushAvailability,
  refreshPushRegistration,
  registerHub,
  syncHubs,
  type PushDeps,
  type SyncDeps,
} from '../register';
import { usePushStatus, type HubPushState } from '../store';

const TOKEN: NativePushToken = { provider: 'apns', token: 'ab'.repeat(32), env: 'sandbox' };

function hub(id: string, signedOut = false): HubRecord {
  return {
    id,
    baseUrl: `https://${id}.example.com`,
    name: id,
    instanceId: id.padEnd(32, '0'),
    version: '0.6.0',
    user: { id: 1, username: 'admin', role: 'admin' },
    addedAt: 0,
    signedOut,
  };
}

function api(put: (path: string, body: unknown) => Promise<unknown>): ApiClient {
  return { put: jest.fn(put) } as unknown as ApiClient;
}

function state(over: Partial<HubPushState> = {}): HubPushState {
  return { registered: false, pushAvailable: true, error: null, at: 1, ...over };
}

function deps(over: Partial<PushDeps> = {}): PushDeps & { calls: string[] } {
  const calls: string[] = [];
  return {
    calls,
    ready: jest.fn(async () => undefined),
    detect: jest.fn(async () => ({ capability: 'ok' as const, apnsEnv: 'sandbox' as const })),
    offered: jest.fn(() => true),
    channels: jest.fn(async () => {
      calls.push('channels');
    }),
    unobscured: jest.fn(async () => {
      calls.push('unobscured');
    }),
    permission: jest.fn(async () => {
      calls.push('permission');
      return true;
    }),
    token: jest.fn(async () => TOKEN),
    sync: jest.fn(async () => undefined),
    forgetToken: jest.fn(async () => {
      calls.push('forgetToken');
    }),
    ...over,
  };
}

function syncDeps(client: ApiClient, hubs: HubRecord[], saved: Record<string, HubPushState> = {}): SyncDeps {
  return {
    hubs: () => hubs,
    api: () => client,
    now: () => 9,
    state: (id) => saved[id],
    save: (id, s) => {
      saved[id] = s;
    },
  };
}

beforeEach(async () => {
  await resetStores();
  __resetLockForTests();
  usePushStatus.setState({ hubs: {} });
});

describe('pushBody', () => {
  it('describes a registration or an unregistration', () => {
    expect(pushBody(TOKEN, { minSeverity: 'critical', privacy: 'generic' })).toEqual({
      provider: 'apns',
      token: 'ab'.repeat(32),
      env: 'sandbox',
      min_severity: 'critical',
      privacy: 'generic',
    });
    expect(pushBody(null, { minSeverity: 'warning', privacy: 'full' })).toEqual({
      provider: '',
      token: '',
      env: '',
      min_severity: 'warning',
      privacy: 'full',
    });
  });
});

describe('registerHub', () => {
  it('stores what the hub answered', async () => {
    const client = api(async () => ({ registered: true, push_available: false }));
    const body = pushBody(TOKEN, { minSeverity: 'warning', privacy: 'full' });
    await expect(registerHub(client, body, 7)).resolves.toEqual({
      registered: true,
      pushAvailable: false,
      error: null,
      at: 7,
    });
    expect(client.put).toHaveBeenCalledWith('/api/v1/mobile/push', body);
  });

  it('keeps a language-pack key for failures', async () => {
    const client = api(async () => {
      throw new ApiError({ kind: 'http', status: 403, code: 'mobile_token_required' });
    });
    const result = await registerHub(client, pushBody(TOKEN, { minSeverity: 'warning', privacy: 'full' }), 1);
    expect(result.registered).toBe(false);
    expect(result.error).toMatch(/^errors\./);
  });

  it('keeps what the hub last said when it cannot be reached (P4-k: temporarily unavailable)', async () => {
    const client = api(async () => {
      throw new ApiError({ kind: 'network' });
    });
    const previous = state({ registered: true, pushAvailable: true, at: 3 });
    await expect(registerHub(client, pushBody(null, { minSeverity: 'warning', privacy: 'full' }), 8, previous)).resolves.toEqual(
      { registered: true, pushAvailable: true, error: 'errors.network', at: 8 },
    );
  });

  it('treats an answer without the expected fields as a failure', async () => {
    const client = api(async () => ({ registered: 'yes' }));
    const result = await registerHub(client, pushBody(TOKEN, { minSeverity: 'warning', privacy: 'full' }), 1);
    expect(result).toEqual({ registered: false, pushAvailable: false, error: 'errors.bad_response', at: 1 });
  });
});

describe('syncHubs', () => {
  it('registers with every hub that is still signed in', async () => {
    const saved: Record<string, HubPushState> = {};
    const client = api(async () => ({ registered: true, push_available: true }));
    await syncHubs(TOKEN, { minSeverity: 'warning', privacy: 'full' }, syncDeps(client, [hub('a'), hub('b', true), hub('c')], saved));
    expect(Object.keys(saved)).toEqual(['a', 'c']);
    expect(client.put).toHaveBeenCalledTimes(2);
  });

  it('can be limited to some hubs', async () => {
    const saved: Record<string, HubPushState> = {};
    const client = api(async () => ({ registered: false, push_available: true }));
    await syncHubs(null, { minSeverity: 'warning', privacy: 'full' }, syncDeps(client, [hub('a'), hub('c')], saved), ['c']);
    expect(Object.keys(saved)).toEqual(['c']);
  });

  it('carries on after a hub fails', async () => {
    const saved: Record<string, HubPushState> = {};
    let n = 0;
    const client = api(async () => {
      n++;
      if (n === 1) throw new ApiError({ kind: 'timeout' });
      return { registered: true, push_available: true };
    });
    await syncHubs(TOKEN, { minSeverity: 'warning', privacy: 'full' }, syncDeps(client, [hub('a'), hub('b')], saved));
    expect(saved.a.error).toBe('errors.timeout');
    expect(saved.b).toEqual({ registered: true, pushAvailable: true, error: null, at: 9 });
  });
});

describe('pushOffered', () => {
  it('is true only when a signed-in hub has a usable relay (decision 3, P4-c)', () => {
    expect(pushOffered([hub('a')], {})).toBe(false);
    expect(pushOffered([hub('a')], { a: state({ pushAvailable: false }) })).toBe(false);
    expect(pushOffered([hub('a', true)], { a: state() })).toBe(false);
    expect(pushOffered([hub('a'), hub('b')], { a: state({ pushAvailable: false }), b: state() })).toBe(true);
    // A removed hub's leftover answer does not count.
    expect(pushOffered([hub('a')], { gone: state() })).toBe(false);
  });
});

describe('notificationPermission', () => {
  it('asks only when allowed to and possible', async () => {
    const granted = { status: 'granted', granted: true, canAskAgain: true, expires: 'never' };
    const undetermined = { status: 'undetermined', granted: false, canAskAgain: true, expires: 'never' };
    const denied = { status: 'denied', granted: false, canAskAgain: false, expires: 'never' };
    const get = jest.mocked(Notifications.getPermissionsAsync);
    const request = jest.mocked(Notifications.requestPermissionsAsync);

    get.mockResolvedValueOnce(granted as never);
    await expect(notificationPermission(true)).resolves.toBe(true);
    expect(request).not.toHaveBeenCalled();

    get.mockResolvedValueOnce(undetermined as never);
    await expect(notificationPermission(false)).resolves.toBe(false);
    expect(request).not.toHaveBeenCalled();

    get.mockResolvedValueOnce(denied as never);
    await expect(notificationPermission(true)).resolves.toBe(false);
    expect(request).not.toHaveBeenCalled();

    get.mockResolvedValueOnce(undetermined as never);
    await expect(notificationPermission(true)).resolves.toBe(true);
    expect(request).toHaveBeenCalledWith({ ios: { allowAlert: true, allowBadge: true, allowSound: true } });
  });
});

describe('enablePush', () => {
  it('creates channels, waits for the lock, asks for permission, then registers', async () => {
    const d = deps();
    await expect(enablePush(d)).resolves.toBe('enabled');
    expect(d.calls).toEqual(['channels', 'unobscured', 'permission']);
    expect(d.permission).toHaveBeenCalledWith(true);
    expect(d.sync).toHaveBeenCalledWith(TOKEN);
    expect(usePrefs.getState().pushEnabled).toBe(true);
  });

  it('stops when the build cannot receive pushes', async () => {
    const d = deps({ detect: jest.fn(async () => ({ capability: 'noApns' as const, apnsEnv: '' as const })) });
    await expect(enablePush(d)).resolves.toBe('unsupported');
    expect(d.permission).not.toHaveBeenCalled();
    expect(usePrefs.getState().pushEnabled).toBe(false);
  });

  it('never asks for permission when no hub has a relay (decision 3, P4-c)', async () => {
    const d = deps({ offered: jest.fn(() => false) });
    await expect(enablePush(d)).resolves.toBe('unavailable');
    expect(d.channels).not.toHaveBeenCalled();
    expect(d.permission).not.toHaveBeenCalled();
    expect(d.token).not.toHaveBeenCalled();
    expect(usePrefs.getState().pushEnabled).toBe(false);
  });

  it('stays off when permission is denied or the token fails', async () => {
    await expect(enablePush(deps({ permission: jest.fn(async () => false) }))).resolves.toBe('denied');
    expect(usePrefs.getState().pushEnabled).toBe(false);
    const failing = deps({
      token: jest.fn(async () => {
        throw new Error('no firebase');
      }),
    });
    await expect(enablePush(failing)).resolves.toBe('failed');
    expect(usePrefs.getState().pushEnabled).toBe(false);
    expect(failing.sync).not.toHaveBeenCalled();
  });

  it('reports a failure instead of throwing when the platform calls fail', async () => {
    const d = deps({
      channels: jest.fn(async () => {
        throw new Error('channel');
      }),
    });
    await expect(enablePush(d)).resolves.toBe('failed');
    expect(usePrefs.getState().pushEnabled).toBe(false);
  });
});

describe('disablePush', () => {
  it('unregisters everywhere', async () => {
    usePrefs.setState({ pushEnabled: true });
    const d = deps();
    await disablePush(d);
    expect(d.sync).toHaveBeenCalledWith(null);
    expect(usePrefs.getState().pushEnabled).toBe(false);
  });

  it('then deletes the FCM/APNs registration on the phone (review M5)', async () => {
    usePrefs.setState({ pushEnabled: true });
    const order: string[] = [];
    const d = deps({
      sync: jest.fn(async () => {
        order.push('sync');
      }),
      forgetToken: jest.fn(async () => {
        order.push('forgetToken');
      }),
    });
    await disablePush(d);
    expect(order).toEqual(['sync', 'forgetToken']);
  });

  it('keeps the registration when push was turned on again meanwhile', async () => {
    usePrefs.setState({ pushEnabled: true });
    const d = deps();
    const disabling = disablePush(d);
    usePrefs.getState().setPushEnabled(true);
    await disabling;
    expect(d.forgetToken).not.toHaveBeenCalled();
  });

  it('carries on when the platform cannot delete it (no Firebase, an older OS)', async () => {
    usePrefs.setState({ pushEnabled: true });
    const d = deps({
      forgetToken: jest.fn(async () => {
        throw new Error('Unregistering for notifications failed: FirebaseApp is not initialized');
      }),
    });
    await expect(disablePush(d)).resolves.toBeUndefined();
    expect(usePrefs.getState().pushEnabled).toBe(false);
    // The queue still runs the next job.
    await expect(refreshPushRegistration(deps())).resolves.toBeUndefined();
  });

  it('uses expo-notifications unregisterForNotificationsAsync by default', async () => {
    await defaultPushDeps.forgetToken();
    expect(Notifications.unregisterForNotificationsAsync).toHaveBeenCalledTimes(1);
  });
});

describe('refreshPushRegistration', () => {
  it('does nothing while push is off', async () => {
    const d = deps();
    await refreshPushRegistration(d);
    expect(d.detect).not.toHaveBeenCalled();
    expect(d.sync).not.toHaveBeenCalled();
  });

  it('retries an unregistration that failed while push is off', async () => {
    useHubs.setState({ hubs: [hub('a'), hub('b'), hub('c', true)] });
    usePushStatus.setState({
      hubs: {
        a: state({ registered: true, error: 'errors.network' }),
        b: state({ registered: false }),
        c: state({ registered: true }),
      },
    });
    const d = deps();
    await refreshPushRegistration(d);
    expect(d.sync).toHaveBeenCalledWith(null, ['a']);
    expect(d.detect).not.toHaveBeenCalled();
    expect(d.permission).not.toHaveBeenCalled();
  });

  it('re-registers without prompting', async () => {
    usePrefs.setState({ pushEnabled: true });
    const d = deps();
    await refreshPushRegistration(d);
    expect(d.permission).toHaveBeenCalledWith(false);
    expect(d.sync).toHaveBeenCalledWith(TOKEN);
  });

  it('skips when permission was revoked in the system settings', async () => {
    usePrefs.setState({ pushEnabled: true });
    const d = deps({ permission: jest.fn(async () => false) });
    await refreshPushRegistration(d);
    expect(d.sync).not.toHaveBeenCalled();
  });

  it('keeps the registration when the token cannot be read right now', async () => {
    usePrefs.setState({ pushEnabled: true });
    const d = deps({
      token: jest.fn(async () => {
        throw new Error('SERVICE_NOT_AVAILABLE');
      }),
    });
    await expect(refreshPushRegistration(d)).resolves.toBeUndefined();
    expect(d.sync).not.toHaveBeenCalled();
    expect(usePrefs.getState().pushEnabled).toBe(true);
  });
});

describe('refreshPushAvailability', () => {
  it('sends nothing on a build that cannot receive pushes (review M2)', async () => {
    const d = deps({ detect: jest.fn(async () => ({ capability: 'noFcm' as const, apnsEnv: '' as const })) });
    await refreshPushAvailability(d);
    expect(d.sync).not.toHaveBeenCalled();
  });

  it('asks every hub with an unregistration while push is off', async () => {
    const d = deps();
    await refreshPushAvailability(d);
    expect(d.sync).toHaveBeenCalledWith(null);
    expect(d.permission).not.toHaveBeenCalled();
    expect(d.token).not.toHaveBeenCalled();
  });

  it('registers again while push is on', async () => {
    usePrefs.setState({ pushEnabled: true });
    const d = deps();
    await refreshPushAvailability(d);
    expect(d.sync).toHaveBeenCalledWith(TOKEN);
  });
});

describe('notePushSession', () => {
  it('records whether the hub has a relay; the new session is not registered yet', async () => {
    const d = deps();
    await notePushSession('h1', true, d, () => 4);
    expect(usePushStatus.getState().hubs.h1).toEqual({ registered: false, pushAvailable: true, error: null, at: 4 });
    expect(d.sync).not.toHaveBeenCalled();
  });

  it('registers the new session at once while push is on (a new hub or another owner)', async () => {
    usePrefs.setState({ pushEnabled: true });
    const d = deps();
    await notePushSession('h1', false, d, () => 4);
    expect(usePushStatus.getState().hubs.h1.pushAvailable).toBe(false);
    // Only the new session's hub: one audit entry, not one per hub (review M1).
    expect(d.sync).toHaveBeenCalledWith(TOKEN, ['h1']);
  });
});

describe('changePushPreferences', () => {
  it('saves and re-registers', async () => {
    usePrefs.setState({ pushEnabled: true });
    const d = deps();
    await changePushPreferences({ minSeverity: 'critical', privacy: 'generic' }, d);
    expect(usePrefs.getState()).toMatchObject({ pushMinSeverity: 'critical', pushPrivacy: 'generic' });
    expect(d.sync).toHaveBeenCalledWith(TOKEN);
  });
});

describe('the default lock wait', () => {
  it('holds the permission prompt while the app lock covers the app', async () => {
    usePrefs.getState().setBiometricLock(true); // cold start: locked
    let done = false;
    const wait = defaultPushDeps.unobscured().then(() => {
      done = true;
    });
    await Promise.resolve();
    expect(done).toBe(false);
    useLock.getState().unlock();
    await wait;
    expect(done).toBe(true);
  });
});

// ---------------------------------------------------------------------------
// Races (review I1): a fake hub that applies each PUT when the test lets it
// arrive, so requests can be delivered in any order.

interface InFlight {
  hubId: string;
  body: { token: string };
  resolve(value: unknown): void;
}

function fakeHubs(ids: string[]) {
  const held: InFlight[] = [];
  const tokens: Record<string, string> = {};
  const clientFor = (hubId: string): ApiClient =>
    ({
      put: jest.fn(
        (_path: string, body: unknown) =>
          new Promise((resolve) => held.push({ hubId, body: body as { token: string }, resolve })),
      ),
    }) as unknown as ApiClient;
  const syncDepsFor: SyncDeps = {
    hubs: () => useHubs.getState().hubs,
    api: (h) => clientFor(h.id),
    now: () => 1,
    state: (id) => usePushStatus.getState().hubs[id],
    save: (id, st) => usePushStatus.getState().setHubState(id, st),
  };
  useHubs.setState({ hubs: ids.map((id) => hub(id)) });
  usePushStatus.setState({ hubs: Object.fromEntries(ids.map((id) => [id, state({ pushAvailable: true })])) });
  /** Lets the newest request reach its hub first: the worst order for an unserialized client. */
  async function deliverNewestFirst(): Promise<void> {
    for (let i = 0; i < 50; i++) {
      await new Promise((r) => setTimeout(r, 0));
      const next = held.pop();
      if (!next) continue;
      tokens[next.hubId] = next.body.token;
      next.resolve({ registered: next.body.token !== '', push_available: true });
    }
  }
  return { held, tokens, syncDepsFor, deliverNewestFirst };
}

function racingDeps(syncDepsFor: SyncDeps): PushDeps {
  return {
    ...deps(),
    sync: (token, hubIds) => {
      const prefs = usePrefs.getState();
      return syncHubs(token, { minSeverity: prefs.pushMinSeverity, privacy: prefs.pushPrivacy }, syncDepsFor, hubIds);
    },
  };
}

describe('one push job at a time (review I1)', () => {
  it('turning push off while the enable PUT is under way leaves every hub without the token', async () => {
    const hubs = fakeHubs(['a', 'b']);
    const d = racingDeps(hubs.syncDepsFor);
    const enabling = enablePush(d);
    await new Promise((r) => setTimeout(r, 0));
    expect(hubs.held).toHaveLength(1); // the enable job's PUT to hub a
    const disabling = disablePush(d);
    expect(usePrefs.getState().pushEnabled).toBe(false); // the switch reads off at once
    await hubs.deliverNewestFirst();
    await Promise.all([enabling, disabling]);
    expect(hubs.tokens).toEqual({ a: '', b: '' });
    expect(usePushStatus.getState().hubs.a.registered).toBe(false);
    expect(usePushStatus.getState().hubs.b.registered).toBe(false);
  });

  it('turning push off during a refresh leaves every hub without the token', async () => {
    usePrefs.setState({ pushEnabled: true });
    const hubs = fakeHubs(['a', 'b']);
    const d = racingDeps(hubs.syncDepsFor);
    const refreshing = refreshPushRegistration(d);
    await new Promise((r) => setTimeout(r, 0));
    const disabling = disablePush(d);
    await hubs.deliverNewestFirst();
    await Promise.all([refreshing, disabling]);
    expect(hubs.tokens).toEqual({ a: '', b: '' });
  });

  it('an availability check racing enablePush leaves every hub with the token', async () => {
    const hubs = fakeHubs(['a', 'b']);
    const d = racingDeps(hubs.syncDepsFor);
    const checking = refreshPushAvailability(d); // push off: unregistration PUTs
    await new Promise((r) => setTimeout(r, 0));
    const enabling = enablePush(d);
    await hubs.deliverNewestFirst();
    await expect(enabling).resolves.toBe('enabled');
    await checking;
    expect(hubs.tokens).toEqual({ a: TOKEN.token, b: TOKEN.token });
    expect(usePushStatus.getState().hubs.a.registered).toBe(true);
    expect(usePushStatus.getState().hubs.b.registered).toBe(true);
  });

  it('sends the preferences current when the job runs, not when it was queued', async () => {
    usePrefs.setState({ pushEnabled: true });
    const hubs = fakeHubs(['a']);
    const d = racingDeps(hubs.syncDepsFor);
    const bodies: unknown[] = [];
    const put = hubs.syncDepsFor.api;
    hubs.syncDepsFor.api = (h) => {
      const client = put(h);
      const original = client.put;
      return {
        put: (path: string, body: unknown) => {
          bodies.push(body);
          return original(path, body);
        },
      } as unknown as ApiClient;
    };
    const first = changePushPreferences({ minSeverity: 'info' }, d);
    const second = changePushPreferences({ minSeverity: 'critical' }, d);
    await hubs.deliverNewestFirst();
    await Promise.all([first, second]);
    expect(bodies).toEqual([
      expect.objectContaining({ min_severity: 'critical' }),
      expect.objectContaining({ min_severity: 'critical' }),
    ]);
  });

  it('an enable overtaken by a disable while the prompt was up does not turn push on', async () => {
    let answer: (granted: boolean) => void = () => undefined;
    const d = deps({ permission: jest.fn(() => new Promise<boolean>((r) => (answer = r))) });
    const enabling = enablePush(d);
    await new Promise((r) => setTimeout(r, 0));
    await disablePush(d);
    answer(true);
    // Not an error to show: the user's later choice stands (review M8).
    await expect(enabling).resolves.toBe('cancelled');
    expect(usePrefs.getState().pushEnabled).toBe(false);
    expect(d.sync).toHaveBeenCalledTimes(1);
    expect(d.sync).toHaveBeenCalledWith(null);
  });

  it('a failed job does not stop the ones after it', async () => {
    usePrefs.setState({ pushEnabled: true });
    const d = deps({
      sync: jest
        .fn()
        .mockRejectedValueOnce(new Error('boom'))
        .mockResolvedValue(undefined),
    });
    await expect(refreshPushRegistration(d)).rejects.toThrow('boom');
    await refreshPushRegistration(d);
    expect(d.sync).toHaveBeenCalledTimes(2);
  });

  it('waits for the stores to load before a job reads them (review M7)', async () => {
    usePrefs.setState({ pushEnabled: true });
    let loaded: () => void = () => undefined;
    const d = deps({ ready: jest.fn(() => new Promise<void>((r) => (loaded = r))) });
    const refreshing = refreshPushRegistration(d);
    await new Promise((r) => setTimeout(r, 0));
    expect(d.detect).not.toHaveBeenCalled();
    loaded();
    await refreshing;
    expect(d.sync).toHaveBeenCalledWith(TOKEN);
  });
});

describe('a hub removed while its request runs', () => {
  it('gets no new status entry (review M4)', async () => {
    useHubs.setState({ hubs: [hub('a')] });
    const client = api(async () => {
      useHubs.setState({ hubs: [] });
      return { registered: true, push_available: true };
    });
    await syncHubs(TOKEN, { minSeverity: 'warning', privacy: 'full' }, {
      hubs: () => useHubs.getState().hubs,
      api: () => client,
      now: () => 1,
      state: () => undefined,
      save: (id, st) => usePushStatus.getState().setHubState(id, st),
    });
    expect(usePushStatus.getState().hubs).toEqual({});
  });
});

describe('notificationPermission and the lock (review M5)', () => {
  it('waits for the lock right before the system prompt', async () => {
    jest
      .mocked(Notifications.getPermissionsAsync)
      .mockResolvedValueOnce({ status: 'undetermined', granted: false, canAskAgain: true, expires: 'never' } as never);
    let unlock: () => void = () => undefined;
    const asking = notificationPermission(true, () => new Promise<void>((r) => (unlock = r)));
    await new Promise((r) => setTimeout(r, 0));
    expect(Notifications.requestPermissionsAsync).not.toHaveBeenCalled();
    unlock();
    await expect(asking).resolves.toBe(true);
    expect(Notifications.requestPermissionsAsync).toHaveBeenCalledTimes(1);
  });
});

describe('native reads that never answer (review I3)', () => {
  afterEach(() => {
    jest.useRealTimers();
  });

  const never = <T,>() => new Promise<T>(() => undefined);

  it('a token read that hangs inside the queue does not hold back a disable', async () => {
    jest.useFakeTimers();
    usePrefs.setState({ pushEnabled: true });
    const d = deps({ token: jest.fn(() => never<NativePushToken>()) });
    const refreshing = refreshPushRegistration(d);
    await jest.advanceTimersByTimeAsync(0);
    expect(d.token).toHaveBeenCalled();
    const disabling = disablePush(d);
    await jest.advanceTimersByTimeAsync(NATIVE_TIMEOUT_MS);
    await refreshing; // the hung refresh gives up and leaves the hubs alone
    await disabling;
    expect(d.sync).toHaveBeenCalledTimes(1);
    expect(d.sync).toHaveBeenCalledWith(null);
  });

  it('a capability or permission read that hangs fails only its own job', async () => {
    jest.useFakeTimers();
    usePrefs.setState({ pushEnabled: true });
    const hungDetect = deps({ detect: jest.fn(() => never<{ capability: 'ok'; apnsEnv: 'sandbox' }>()) });
    const first = refreshPushRegistration(hungDetect);
    const hungPermission = deps({ permission: jest.fn(() => never<boolean>()) });
    const second = refreshPushRegistration(hungPermission);
    const ok = deps();
    const third = refreshPushRegistration(ok);
    await jest.advanceTimersByTimeAsync(2 * NATIVE_TIMEOUT_MS);
    await Promise.all([first, second, third]);
    expect(hungDetect.sync).not.toHaveBeenCalled();
    expect(hungPermission.sync).not.toHaveBeenCalled();
    expect(ok.sync).toHaveBeenCalledWith(TOKEN);
  });

  it('enablePush gives up on a token read that never answers', async () => {
    jest.useFakeTimers();
    const d = deps({ token: jest.fn(() => never<NativePushToken>()) });
    const enabling = enablePush(d);
    await jest.advanceTimersByTimeAsync(NATIVE_TIMEOUT_MS);
    await expect(enabling).resolves.toBe('failed');
    expect(usePrefs.getState().pushEnabled).toBe(false);
  });

  it('a phone-token read that stalls fails only that hub, as a timeout, and the sync carries on (final review I3)', async () => {
    jest.useFakeTimers();
    const fetchImpl = jest.fn<ReturnType<FetchLike>, Parameters<FetchLike>>(async () => ({
      status: 200,
      headers: { get: () => null },
      text: async () => JSON.stringify({ registered: false, push_available: true }),
    }));
    const stalled = createApiClient({ baseUrl: 'https://a.example.com', getToken: () => never<string>(), fetchImpl });
    const fine = createApiClient({ baseUrl: 'https://b.example.com', getToken: () => 'ovp_mob_b', fetchImpl });
    const saved: Record<string, HubPushState> = {};
    const d = { ...syncDeps(stalled, [hub('a'), hub('b')], saved), api: (h: HubRecord) => (h.id === 'a' ? stalled : fine) };
    const unregistering = syncHubs(null, { minSeverity: 'warning', privacy: 'full' }, d);
    await jest.advanceTimersByTimeAsync(TOKEN_READ_TIMEOUT_MS);
    await unregistering;
    expect(saved.a.error).toBe('errors.timeout');
    expect(saved.b).toEqual({ registered: false, pushAvailable: true, error: null, at: 9 });
    expect(fetchImpl).toHaveBeenCalledTimes(1);
    expect(fetchImpl.mock.calls[0]![0]).toBe('https://b.example.com/api/v1/mobile/push');
  });

  it('a token deletion that never answers does not hold back the next job', async () => {
    jest.useFakeTimers();
    usePrefs.setState({ pushEnabled: true });
    const d = deps({ forgetToken: jest.fn(() => never<void>()) });
    const disabling = disablePush(d);
    const next = deps();
    const refreshing = refreshPushRegistration(next);
    await jest.advanceTimersByTimeAsync(NATIVE_TIMEOUT_MS);
    await disabling;
    await refreshing;
    expect(next.ready).toHaveBeenCalled();
  });

  it('waits as long as the user needs for the permission prompt', async () => {
    jest.useFakeTimers();
    let answer: (granted: boolean) => void = () => undefined;
    const d = deps({ permission: jest.fn(() => new Promise<boolean>((r) => (answer = r))) });
    const enabling = enablePush(d);
    await jest.advanceTimersByTimeAsync(3 * NATIVE_TIMEOUT_MS);
    answer(true);
    await expect(enabling).resolves.toBe('enabled');
  });
});
