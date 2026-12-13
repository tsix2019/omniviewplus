import { Alert as NativeAlert } from 'react-native';

import { ApiError } from '@/api/errors';
import { apiForHub } from '@/api/session';
import type { Alert } from '@/api/types';
import { patchAlertCaches } from '@/data/alerts';
import { initI18n } from '@/i18n';
import { useHubs, type HubRecord } from '@/stores/hubs';
import { hubRecord, resetStores } from '@/test/fixtures';

import { defaultResponseDeps, handleNotificationResponse, openAlertUrl, type ResponseDeps } from '../response';

jest.mock('@/api/session', () => ({ apiForHub: jest.fn() }));
jest.mock('@/data/alerts', () => ({ patchAlertCaches: jest.fn() }));

const HUB_A = 'a'.repeat(32);

function hub(id: string, role: 'viewer' | 'operator' = 'operator'): HubRecord {
  return {
    id,
    baseUrl: `https://${id}.example.com`,
    name: id,
    instanceId: HUB_A,
    version: '1.0.0',
    user: { id: 1, username: 'u', role },
    addedAt: 0,
    signedOut: false,
  };
}

function push(action: string, data: Record<string, string>) {
  return {
    actionIdentifier: action,
    notification: { request: { content: { data: {} }, trigger: { type: 'push', payload: data } } },
  };
}

function deps(over: Partial<ResponseDeps> = {}): ResponseDeps {
  return {
    ready: jest.fn(async () => undefined),
    unobscured: jest.fn(async () => undefined),
    findHub: jest.fn((instanceId: string) => (instanceId === HUB_A ? hub('h2') : null)),
    hubSignedOut: jest.fn(() => false),
    openAlert: jest.fn(() => true),
    openAlertList: jest.fn(),
    ack: jest.fn(async () => undefined),
    report: jest.fn(),
    t: (key, options) => (options ? `${key}:${JSON.stringify(options)}` : key),
    ...over,
  };
}

/** A promise the test resolves by hand: stands in for the app lock. */
function gate() {
  let open!: () => void;
  const promise = new Promise<void>((resolve) => {
    open = resolve;
  });
  return { promise, open };
}

async function flush() {
  for (let i = 0; i < 5; i++) await Promise.resolve();
}

const TAP = 'expo.modules.notifications.actions.DEFAULT';

describe('openAlertUrl', () => {
  it('builds the deep link Live Activities open', () => {
    expect(openAlertUrl(HUB_A, 9)).toBe(`ovp://open-alert?hub=${HUB_A}&alert=9`);
  });
});

describe('handleNotificationResponse', () => {
  it('opens the alert on the right hub on tap', async () => {
    const d = deps();
    await handleNotificationResponse(push(TAP, { hub: HUB_A, alert_id: '9', event: 'fired' }), d);
    expect(d.ack).not.toHaveBeenCalled();
    expect(d.openAlert).toHaveBeenCalledWith(HUB_A, 9);
    expect(d.report).not.toHaveBeenCalled();
  });

  it('opens the alert list for pushes without an alert id', async () => {
    const d = deps();
    await handleNotificationResponse(push(TAP, { hub: HUB_A, event: 'test' }), d);
    expect(d.openAlertList).toHaveBeenCalledWith(expect.objectContaining({ id: 'h2' }));
    expect(d.openAlert).not.toHaveBeenCalled();
  });

  it('acknowledges first when the action was pressed', async () => {
    const d = deps();
    await handleNotificationResponse(push('ack', { hub: HUB_A, alert_id: '9', event: 'fired' }), d);
    expect(d.ack).toHaveBeenCalledWith(expect.objectContaining({ id: 'h2' }), 9);
    expect(d.report).toHaveBeenCalledWith('push.ackDone');
    expect(d.openAlert).toHaveBeenCalledWith(HUB_A, 9);
  });

  it('does not acknowledge for a viewer', async () => {
    const d = deps({ findHub: jest.fn(() => hub('h2', 'viewer')) });
    await handleNotificationResponse(push('ack', { hub: HUB_A, alert_id: '9', event: 'fired' }), d);
    expect(d.ack).not.toHaveBeenCalled();
    expect(d.openAlert).toHaveBeenCalledWith(HUB_A, 9);
  });

  it('does not acknowledge on a plain tap or without an alert id', async () => {
    const d = deps();
    await handleNotificationResponse(push(TAP, { hub: HUB_A, alert_id: '9', event: 'fired' }), d);
    await handleNotificationResponse(push('ack', { hub: HUB_A, event: 'fired' }), d);
    expect(d.ack).not.toHaveBeenCalled();
  });

  it('reports a failed acknowledgement and still opens the alert', async () => {
    const d = deps({
      ack: jest.fn(async () => {
        throw new ApiError({ kind: 'http', status: 403, code: 'forbidden' });
      }),
    });
    await handleNotificationResponse(push('ack', { hub: HUB_A, alert_id: '9', event: 'fired' }), d);
    expect(jest.mocked(d.report).mock.calls[0][0]).toMatch(/^push\.ackFailed:/);
    expect(jest.mocked(d.report).mock.calls[0][0]).toContain('errors.forbidden');
    expect(d.openAlert).toHaveBeenCalled();
  });

  it('says so when the hub is not in the app', async () => {
    const d = deps();
    await handleNotificationResponse(push(TAP, { hub: 'c'.repeat(32), alert_id: '1', event: 'fired' }), d);
    expect(d.report).toHaveBeenCalledWith('push.hubMissing');
    expect(d.openAlert).not.toHaveBeenCalled();
    expect(d.openAlertList).not.toHaveBeenCalled();
  });

  it('says so when the user is signed out of that hub, and does not acknowledge', async () => {
    const d = deps({ findHub: jest.fn(() => null), hubSignedOut: jest.fn((id: string) => id === HUB_A) });
    await handleNotificationResponse(push('ack', { hub: HUB_A, alert_id: '1', event: 'fired' }), d);
    expect(d.ack).not.toHaveBeenCalled();
    expect(d.report).toHaveBeenCalledWith('push.hubSignedOut');
    expect(d.openAlert).not.toHaveBeenCalled();
  });

  it('does nothing for a push that names no hub', async () => {
    const d = deps();
    await handleNotificationResponse(push('ack', { alert_id: '1', event: 'fired' }), d);
    await handleNotificationResponse(push(TAP, { hub: 'not-a-hub', alert_id: '1' }), d);
    expect(d.findHub).not.toHaveBeenCalled();
    expect(d.ack).not.toHaveBeenCalled();
    expect(d.report).not.toHaveBeenCalled();
    expect(d.openAlert).not.toHaveBeenCalled();
    expect(d.openAlertList).not.toHaveBeenCalled();
  });

  it('reads the hubs only once they are loaded (cold start)', async () => {
    const loaded = gate();
    const d = deps({ ready: jest.fn(() => loaded.promise) });
    const done = handleNotificationResponse(push('ack', { hub: HUB_A, alert_id: '9', event: 'fired' }), d);
    await flush();
    expect(d.findHub).not.toHaveBeenCalled();
    expect(d.ack).not.toHaveBeenCalled();
    loaded.open();
    await done;
    expect(d.ack).toHaveBeenCalled();
  });

  describe('behind the app lock (P4-h, P4-o)', () => {
    it('opens the target only after unlock', async () => {
      const lock = gate();
      const d = deps({ unobscured: jest.fn(() => lock.promise) });
      const done = handleNotificationResponse(push(TAP, { hub: HUB_A, alert_id: '9', event: 'fired' }), d);
      await flush();
      expect(d.openAlert).not.toHaveBeenCalled();
      lock.open();
      await done;
      expect(d.openAlert).toHaveBeenCalledWith(HUB_A, 9);
    });

    it('acknowledges without unlocking, but shows nothing until unlock', async () => {
      const lock = gate();
      const d = deps({ unobscured: jest.fn(() => lock.promise) });
      const done = handleNotificationResponse(push('ack', { hub: HUB_A, alert_id: '9', event: 'fired' }), d);
      await flush();
      expect(d.ack).toHaveBeenCalledWith(expect.objectContaining({ id: 'h2' }), 9);
      expect(d.report).not.toHaveBeenCalled();
      expect(d.openAlert).not.toHaveBeenCalled();
      lock.open();
      await done;
      expect(d.report).toHaveBeenCalledWith('push.ackDone');
      expect(d.openAlert).toHaveBeenCalledWith(HUB_A, 9);
    });

    it('says the hub is missing when it was removed while the app was locked', async () => {
      const lock = gate();
      let present = true;
      const d = deps({
        unobscured: jest.fn(() => lock.promise),
        findHub: jest.fn(() => (present ? hub('h2') : null)),
      });
      const done = handleNotificationResponse(push(TAP, { hub: HUB_A, event: 'test' }), d);
      await flush();
      present = false;
      lock.open();
      await done;
      expect(d.openAlertList).not.toHaveBeenCalled();
      expect(d.report).toHaveBeenCalledWith('push.hubMissing');
    });

    it('the newest notification wins when several wait for the unlock', async () => {
      const lock = gate();
      const d = deps({ unobscured: jest.fn(() => lock.promise) });
      const first = handleNotificationResponse(push(TAP, { hub: HUB_A, alert_id: '1', event: 'fired' }), d);
      await flush();
      const second = handleNotificationResponse(push(TAP, { hub: HUB_A, alert_id: '2', event: 'fired' }), d);
      await flush();
      lock.open();
      await Promise.all([first, second]);
      expect(d.openAlert).toHaveBeenCalledTimes(1);
      expect(d.openAlert).toHaveBeenCalledWith(HUB_A, 2);
    });
  });

  it('reports a hub that disappeared when the alert could not be opened', async () => {
    const d = deps({ openAlert: jest.fn(() => false) });
    await handleNotificationResponse(push(TAP, { hub: HUB_A, alert_id: '9', event: 'fired' }), d);
    expect(d.report).toHaveBeenCalledWith('push.hubMissing');
  });

  it('logs nothing, even when acknowledging fails', async () => {
    const spies = (['log', 'info', 'warn', 'error', 'debug'] as const).map((m) =>
      jest.spyOn(console, m).mockImplementation(() => undefined),
    );
    const d = deps({
      ack: jest.fn(async () => {
        throw new Error('boom');
      }),
    });
    await handleNotificationResponse(push('ack', { hub: HUB_A, alert_id: '9', event: 'fired' }), d);
    for (const spy of spies) {
      expect(spy).not.toHaveBeenCalled();
      spy.mockRestore();
    }
  });
});

describe('defaultResponseDeps', () => {
  beforeEach(async () => {
    initI18n('en');
    await resetStores();
  });

  it('finds signed-in hubs by instance id and tells signed-out ones apart', () => {
    const signedIn = { ...hubRecord('h1'), instanceId: HUB_A };
    const signedOut = { ...hubRecord('h2', true), instanceId: 'b'.repeat(32) };
    useHubs.setState({ hubs: [signedIn, signedOut], activeHubId: 'h1' });
    expect(defaultResponseDeps.findHub(HUB_A)?.id).toBe('h1');
    expect(defaultResponseDeps.findHub('b'.repeat(32))).toBeNull();
    expect(defaultResponseDeps.hubSignedOut('b'.repeat(32))).toBe(true);
    expect(defaultResponseDeps.hubSignedOut(HUB_A)).toBe(false);
    expect(defaultResponseDeps.hubSignedOut('c'.repeat(32))).toBe(false);
  });

  it('acknowledges with the phone token of that hub and patches the cached alert', async () => {
    const answer = { id: 9, acked_by: 'u' } as unknown as Alert;
    const post = jest.fn(async () => answer);
    jest.mocked(apiForHub).mockReturnValue({ post } as never);
    const target = hubRecord('h1');
    await defaultResponseDeps.ack(target, 9);
    expect(apiForHub).toHaveBeenCalledWith(target);
    expect(post).toHaveBeenCalledWith('/api/v1/alerts/9/ack');
    expect(patchAlertCaches).toHaveBeenCalledWith(expect.anything(), 'h1', answer);
  });

  it('reports with a plain dialog that carries no alert text', () => {
    const spy = jest.spyOn(NativeAlert, 'alert').mockImplementation(() => undefined);
    defaultResponseDeps.report('Alert acknowledged.');
    expect(spy).toHaveBeenCalledWith('OmniViewPlus', 'Alert acknowledged.');
    spy.mockRestore();
  });
});
