import * as Notifications from 'expo-notifications';

import type { ApiClient } from '@/api/client';
import { ApiError } from '@/api/errors';
import { __resetLockForTests, useLock } from '@/security/lockStore';
import { useHubs, type HubRecord } from '@/stores/hubs';
import { usePrefs } from '@/stores/prefs';
import { resetStores } from '@/test/fixtures';

import type { NativePushToken } from '../nativeToken';
import {
  changePushPreferences,
  defaultPushDeps,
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
  it('asks every hub with an unregistration while push is off', async () => {
    const d = deps();
    await refreshPushAvailability(d);
    expect(d.sync).toHaveBeenCalledWith(null);
    expect(d.detect).not.toHaveBeenCalled();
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
    expect(d.sync).toHaveBeenCalledWith(TOKEN);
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
