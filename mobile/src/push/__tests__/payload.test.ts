import { extractPushData } from '../payload';

const HUB = '0123456789abcdef0123456789abcdef';

describe('extractPushData', () => {
  it('reads iOS keys that sit next to aps', () => {
    const n = {
      request: {
        content: { data: null },
        trigger: {
          type: 'push',
          payload: {
            aps: { alert: { title: 't', body: 'b' }, 'interruption-level': 'time-sensitive', category: 'OVP_ALERT_FIRED' },
            alert_id: '9',
            hub: HUB,
            event: 'fired',
          },
        },
      },
    };
    expect(extractPushData(n)).toEqual({ hub: HUB, alertId: 9, event: 'fired', severity: 'critical' });
  });

  it('reads the FCM data map on Android', () => {
    const n = {
      request: {
        content: { data: { hub: HUB, alert_id: '12', event: 'resolved', severity: 'warning' } },
        trigger: { type: 'push', remoteMessage: { data: { hub: HUB, alert_id: '12', event: 'resolved', severity: 'warning' } } },
      },
    };
    expect(extractPushData(n)).toEqual({ hub: HUB, alertId: 12, event: 'resolved', severity: 'warning' });
  });

  it('reads local notifications from content.data', () => {
    const n = { request: { content: { data: { hub: HUB, alert_id: '3', event: 'ongoing' } }, trigger: null } };
    expect(extractPushData(n)).toMatchObject({ hub: HUB, alertId: 3, event: 'ongoing' });
  });

  it('reads digest pushes, which carry no alert id', () => {
    const n = { request: { content: { data: { hub: HUB, event: 'digest', severity: 'warning' } }, trigger: null } };
    expect(extractPushData(n)).toEqual({ hub: HUB, alertId: null, event: 'digest', severity: 'warning' });
  });

  it('tolerates test and security pushes without an alert id, and garbage', () => {
    const test = { request: { content: { data: {} }, trigger: { type: 'push', payload: { hub: HUB, event: 'test' } } } };
    expect(extractPushData(test)).toEqual({ hub: HUB, alertId: null, event: 'test', severity: null });
    const junk = { request: { content: { data: { alert_id: 'x', severity: 'loud' } } } };
    expect(extractPushData(junk)).toEqual({ hub: null, alertId: null, event: null, severity: null });
  });

  // Defensive parsing (dispatch): a payload that does not name a hub the way
  // the hub does (32 lowercase hex digits) is not routable.
  it('drops a hub id that is not 32 lowercase hex digits', () => {
    for (const hub of ['ABCDEF0123456789ABCDEF0123456789', 'a'.repeat(31), 'a'.repeat(33), 'https://evil.example', ' ' + 'a'.repeat(32)]) {
      const n = { request: { content: { data: { hub, alert_id: '1', event: 'fired' } } } };
      expect(extractPushData(n).hub).toBeNull();
    }
  });

  it('drops alert ids that are not safe positive integers', () => {
    for (const id of ['0', '-1', '1.5', '1e3', '01', '99999999999999999', ' 1']) {
      const n = { request: { content: { data: { hub: HUB, alert_id: id } } } };
      expect(extractPushData(n).alertId).toBeNull();
    }
  });

  it('drops unknown events and non-string values', () => {
    const n = {
      request: {
        content: { data: { hub: HUB, event: '<b>fired</b>' } },
        trigger: { type: 'push', payload: { alert_id: 7, severity: ['critical'] } },
      },
    };
    expect(extractPushData(n)).toEqual({ hub: HUB, alertId: null, event: null, severity: null });
  });

  it('ignores a non-push trigger and malformed shapes without throwing', () => {
    const shapes: unknown[] = [
      { request: { content: {}, trigger: { type: 'timeInterval', payload: { hub: HUB } } } },
      { request: { content: { data: [HUB] }, trigger: { type: 'push', payload: 'hub', remoteMessage: { data: null } } } },
      { request: { content: { data: 'x' }, trigger: { type: 'push', payload: { aps: 'nope' } } } },
    ];
    for (const n of shapes) {
      expect(extractPushData(n as never)).toEqual({ hub: null, alertId: null, event: null, severity: null });
    }
  });

  it('leaves severity unknown on a generic APNs push without an interruption level', () => {
    const n = { request: { content: { data: null }, trigger: { type: 'push', payload: { aps: {}, hub: HUB } } } };
    expect(extractPushData(n).severity).toBeNull();
  });
});
