import { router } from 'expo-router';
import { Alert as NativeAlert } from 'react-native';

import { apiForHub } from '@/api/session';
import { initI18n } from '@/i18n';
import { useHubs, type HubRecord } from '@/stores/hubs';
import { hubRecord, resetStores } from '@/test/fixtures';

import { defaultResponseDeps, handleNotificationResponse, openAlertUrl, type ResponseDeps } from '../response';

jest.mock('@/api/session', () => ({ apiForHub: jest.fn() }));
jest.mock('expo-router', () => ({ router: { push: jest.fn() } }));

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
    openAlertReview: jest.fn(() => true),
    openAlertList: jest.fn(),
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
    expect(d.openAlert).toHaveBeenCalledWith(HUB_A, 9);
    expect(d.openAlertReview).not.toHaveBeenCalled();
    expect(d.report).not.toHaveBeenCalled();
  });

  it('opens the alert list for pushes without an alert id', async () => {
    const d = deps();
    await handleNotificationResponse(push(TAP, { hub: HUB_A, event: 'test' }), d);
    expect(d.openAlertList).toHaveBeenCalledWith(expect.objectContaining({ id: 'h2' }));
    expect(d.openAlert).not.toHaveBeenCalled();
  });

  // P4-s: the push may be forged (the relay is not authenticated), so the
  // action only opens the hub's own alert, where the user confirms.
  it('"Review & acknowledge" opens the alert for review and posts nothing', async () => {
    const d = deps();
    await handleNotificationResponse(push('ack', { hub: HUB_A, alert_id: '9', event: 'fired' }), d);
    expect(d.openAlertReview).toHaveBeenCalledWith(HUB_A, 9);
    expect(d.openAlert).not.toHaveBeenCalled();
    expect(d.report).not.toHaveBeenCalled();
    expect(Object.keys(d)).not.toContain('ack');
  });

  it('opens the review for a viewer too; the alert screen says who may acknowledge', async () => {
    const d = deps({ findHub: jest.fn(() => hub('h2', 'viewer')) });
    await handleNotificationResponse(push('ack', { hub: HUB_A, alert_id: '9', event: 'fired' }), d);
    expect(d.openAlertReview).toHaveBeenCalledWith(HUB_A, 9);
  });

  it('opens the alert list when the action comes without an alert id', async () => {
    const d = deps();
    await handleNotificationResponse(push('ack', { hub: HUB_A, event: 'fired' }), d);
    expect(d.openAlertReview).not.toHaveBeenCalled();
    expect(d.openAlertList).toHaveBeenCalledWith(expect.objectContaining({ id: 'h2' }));
  });

  it('says so when the hub is not in the app', async () => {
    const d = deps();
    await handleNotificationResponse(push(TAP, { hub: 'c'.repeat(32), alert_id: '1', event: 'fired' }), d);
    await handleNotificationResponse(push('ack', { hub: 'c'.repeat(32), alert_id: '1', event: 'fired' }), d);
    expect(d.report).toHaveBeenNthCalledWith(1, 'push.hubMissing');
    expect(d.report).toHaveBeenNthCalledWith(2, 'push.hubMissing');
    expect(d.openAlert).not.toHaveBeenCalled();
    expect(d.openAlertReview).not.toHaveBeenCalled();
    expect(d.openAlertList).not.toHaveBeenCalled();
  });

  it('says so when the user is signed out of that hub', async () => {
    const d = deps({ findHub: jest.fn(() => null), hubSignedOut: jest.fn((id: string) => id === HUB_A) });
    await handleNotificationResponse(push('ack', { hub: HUB_A, alert_id: '1', event: 'fired' }), d);
    expect(d.report).toHaveBeenCalledWith('push.hubSignedOut');
    expect(d.openAlertReview).not.toHaveBeenCalled();
  });

  it('does nothing for a push that names no hub', async () => {
    const d = deps();
    await handleNotificationResponse(push('ack', { alert_id: '1', event: 'fired' }), d);
    await handleNotificationResponse(push(TAP, { hub: 'not-a-hub', alert_id: '1' }), d);
    expect(d.findHub).not.toHaveBeenCalled();
    expect(d.report).not.toHaveBeenCalled();
    expect(d.openAlert).not.toHaveBeenCalled();
    expect(d.openAlertReview).not.toHaveBeenCalled();
    expect(d.openAlertList).not.toHaveBeenCalled();
  });

  it('reads the hubs only once they are loaded (cold start)', async () => {
    const loaded = gate();
    const d = deps({ ready: jest.fn(() => loaded.promise) });
    const done = handleNotificationResponse(push(TAP, { hub: HUB_A, alert_id: '9', event: 'fired' }), d);
    await flush();
    expect(d.findHub).not.toHaveBeenCalled();
    loaded.open();
    await done;
    expect(d.openAlert).toHaveBeenCalled();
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

    it('opens the review only after unlock, and looks nothing up before', async () => {
      const lock = gate();
      const d = deps({ unobscured: jest.fn(() => lock.promise) });
      const done = handleNotificationResponse(push('ack', { hub: HUB_A, alert_id: '9', event: 'fired' }), d);
      await flush();
      expect(d.findHub).not.toHaveBeenCalled();
      expect(d.openAlertReview).not.toHaveBeenCalled();
      lock.open();
      await done;
      expect(d.openAlertReview).toHaveBeenCalledWith(HUB_A, 9);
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
      const first = handleNotificationResponse(push('ack', { hub: HUB_A, alert_id: '1', event: 'fired' }), d);
      await flush();
      const second = handleNotificationResponse(push(TAP, { hub: HUB_A, alert_id: '2', event: 'fired' }), d);
      await flush();
      lock.open();
      await Promise.all([first, second]);
      expect(d.openAlertReview).not.toHaveBeenCalled();
      expect(d.report).not.toHaveBeenCalled();
      expect(d.openAlert).toHaveBeenCalledTimes(1);
      expect(d.openAlert).toHaveBeenCalledWith(HUB_A, 2);
    });
  });

  it('reports a hub that disappeared when the alert could not be opened', async () => {
    const d = deps({ openAlert: jest.fn(() => false), openAlertReview: jest.fn(() => false) });
    await handleNotificationResponse(push(TAP, { hub: HUB_A, alert_id: '9', event: 'fired' }), d);
    await handleNotificationResponse(push('ack', { hub: HUB_A, alert_id: '9', event: 'fired' }), d);
    expect(d.report).toHaveBeenNthCalledWith(1, 'push.hubMissing');
    expect(d.report).toHaveBeenNthCalledWith(2, 'push.hubMissing');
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

  it('the action makes no request: it switches hub and opens the review screen', async () => {
    const operator = { ...hubRecord('h1'), instanceId: HUB_A, user: { id: 1, username: 'u', role: 'operator' as const } };
    useHubs.setState({ hubs: [{ ...hubRecord('h0'), instanceId: 'b'.repeat(32) }, operator], activeHubId: 'h0' });
    const spies = (['log', 'info', 'warn', 'error', 'debug'] as const).map((m) =>
      jest.spyOn(console, m).mockImplementation(() => undefined),
    );
    await handleNotificationResponse(push('ack', { hub: HUB_A, alert_id: '9', event: 'fired' }));
    expect(apiForHub).not.toHaveBeenCalled();
    expect(useHubs.getState().activeHubId).toBe('h1');
    expect(router.push).toHaveBeenCalledWith('/alert/9?review=ack');
    for (const spy of spies) {
      expect(spy).not.toHaveBeenCalled();
      spy.mockRestore();
    }
  });

  it('reports with a plain dialog that carries no alert text', () => {
    const spy = jest.spyOn(NativeAlert, 'alert').mockImplementation(() => undefined);
    defaultResponseDeps.report('This notification is from a server that is not added in this app.');
    expect(spy).toHaveBeenCalledWith('OmniViewPlus', 'This notification is from a server that is not added in this app.');
    spy.mockRestore();
  });
});
