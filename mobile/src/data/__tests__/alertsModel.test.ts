import type { Alert, AlertList } from '@/api/types';

import {
  alertDurationSeconds,
  canAck,
  findAlert,
  historyItems,
  isAckable,
  isAckGone,
  patchListedAlert,
  revertAck,
  withAck,
  withPatchedAlert,
} from '../alertsModel';
import { canAck as rolesCanAck } from '../roles';
import { ApiError } from '@/api/errors';

function alert(id: number, patch: Partial<Alert> = {}): Alert {
  return {
    id,
    rule_id: 1,
    device_id: 1,
    device_name: 'nas',
    key: `k${id}`,
    kind: 'metric',
    severity: 'warning',
    title: `a${id}`,
    detail: '',
    value: null,
    fired_at: 1_000,
    resolved_at: null,
    last_notified_at: 0,
    acked_by: '',
    acked_at: null,
    facts: null,
    ...patch,
  };
}

function list(...items: Alert[]): AlertList {
  return { items, next_cursor: null };
}

describe('alerts model', () => {
  it('lets operators and admins acknowledge, through the shared role helper', () => {
    expect(canAck).toBe(rolesCanAck);
    expect(canAck('viewer')).toBe(false);
    expect(canAck('operator')).toBe(true);
    expect(canAck('admin')).toBe(true);
    expect(canAck('admin', true)).toBe(false);
  });

  it('acknowledges firing, unacknowledged alerts only', () => {
    expect(isAckable(alert(1))).toBe(true);
    expect(isAckable(alert(1, { acked_by: 'ops' }))).toBe(false);
    expect(isAckable(alert(1, { resolved_at: 5 }))).toBe(false);
  });

  it('finds an alert in cached lists', () => {
    const a = list(alert(1));
    const b = list(alert(2));
    expect(findAlert([undefined, a, b], 2)?.id).toBe(2);
    expect(findAlert([a], 3)).toBeNull();
  });

  it('measures how long an alert fired', () => {
    expect(alertDurationSeconds(alert(1, { fired_at: 1_000, resolved_at: 61_000 }), 999_999)).toBe(60);
    expect(alertDurationSeconds(alert(1, { fired_at: 1_000 }), 121_000)).toBe(120);
    expect(alertDurationSeconds(alert(1, { fired_at: 5_000 }), 1_000)).toBe(0);
  });

  it('flattens history pages without repeating an alert', () => {
    const pages = [list(alert(5), alert(4)), list(alert(4), alert(3))];
    expect(historyItems(pages).map((a) => a.id)).toEqual([5, 4, 3]);
    expect(historyItems(undefined)).toEqual([]);
  });

  it('treats 404 and 409 answers to an acknowledgement as "already resolved or acknowledged"', () => {
    expect(isAckGone(new ApiError({ kind: 'http', status: 404, code: 'not_found' }))).toBe(true);
    expect(isAckGone(new ApiError({ kind: 'http', status: 409, code: 'conflict' }))).toBe(true);
    expect(isAckGone(new ApiError({ kind: 'http', status: 403, code: 'forbidden' }))).toBe(false);
    expect(isAckGone(new Error('x'))).toBe(false);
  });
});

describe('acknowledging in cached lists', () => {
  it('marks a listed, ackable alert as acknowledged and leaves the rest alone', () => {
    const before = list(alert(1), alert(2));
    const after = withAck(before, 2, 'ops', 50);
    expect(after.items[1]).toMatchObject({ id: 2, acked_by: 'ops', acked_at: 50 });
    expect(after.items[0]).toBe(before.items[0]);
    expect(withAck(before, 9, 'ops', 50)).toBe(before);
    const acked = list(alert(1, { acked_by: 'x', acked_at: 3 }));
    expect(withAck(acked, 1, 'ops', 50)).toBe(acked);
  });

  it('reverts only its own optimistic acknowledgement and keeps later changes', () => {
    const optimistic = list(alert(1, { acked_by: 'ops', acked_at: 50, resolved_at: 70 }));
    const reverted = revertAck(optimistic, 1, 'ops', 50);
    expect(reverted.items[0]).toMatchObject({ acked_by: '', acked_at: null, resolved_at: 70 });
    // Acknowledged by someone else (or answered by the hub) since: left as it is.
    const other = list(alert(1, { acked_by: 'ana', acked_at: 60 }));
    expect(revertAck(other, 1, 'ops', 50)).toBe(other);
    expect(revertAck(optimistic, 2, 'ops', 50)).toBe(optimistic);
  });

  it('puts the hub answer into a firing list, dropping it once resolved', () => {
    const before = list(alert(1), alert(2));
    const acked = alert(2, { acked_by: 'ops', acked_at: 9 });
    expect(withPatchedAlert(before, acked, { firing: true }).items[1]).toBe(acked);
    const resolved = alert(2, { resolved_at: 10 });
    expect(withPatchedAlert(before, resolved, { firing: true }).items.map((a) => a.id)).toEqual([1]);
    // Not listed: a firing list is not extended by an acknowledgement.
    expect(withPatchedAlert(before, alert(3), { firing: true })).toBe(before);
    // Other lists just replace it.
    expect(withPatchedAlert(before, resolved, { firing: false }).items[1]).toBe(resolved);
  });

  it('keeps an escalation time the hub left out of an event', () => {
    const known = alert(1, { escalated_at: 400 });
    const event = alert(1, { resolved_at: 500 });
    expect(patchListedAlert(known, event)).toEqual({ ...event, escalated_at: 400 });
    const escalated = alert(1, { escalated_at: 600 });
    expect(patchListedAlert(known, escalated)).toBe(escalated);
  });
});
