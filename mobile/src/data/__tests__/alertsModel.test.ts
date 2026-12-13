import type { Alert, AlertList } from '@/api/types';

import {
  alertDurationSeconds,
  canAck,
  findAlert,
  historyItems,
  isAckable,
  isAlertGone,
  mergeResolvedIntoHistory,
  patchAckAnswer,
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

  it('reads only a 404 answer to an acknowledgement as "the alert no longer exists"', () => {
    expect(isAlertGone(new ApiError({ kind: 'http', status: 404, code: 'not_found' }))).toBe(true);
    // The hub never answers an acknowledgement with 409: it is an ordinary failure.
    expect(isAlertGone(new ApiError({ kind: 'http', status: 409, code: 'conflict' }))).toBe(false);
    expect(isAlertGone(new ApiError({ kind: 'http', status: 403, code: 'forbidden' }))).toBe(false);
    expect(isAlertGone(new Error('x'))).toBe(false);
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

  it('keeps an acknowledgement a stale copy lacks (the hub never clears one)', () => {
    const acked = alert(1, { acked_by: 'ops', acked_at: 300 });
    const stale = alert(1, { resolved_at: 500 });
    expect(patchListedAlert(acked, stale)).toEqual({ ...stale, acked_by: 'ops', acked_at: 300 });
    const reacked = alert(1, { acked_by: 'ana', acked_at: 400 });
    expect(patchListedAlert(acked, reacked)).toBe(reacked);
  });
});

describe('an acknowledgement answer', () => {
  it('never moves a resolved alert back to firing', () => {
    const known = alert(1, { resolved_at: 900, escalated_at: 400 });
    const answer = alert(1, { acked_by: 'ops', acked_at: 800 });
    expect(patchAckAnswer(known, answer)).toEqual({ ...answer, resolved_at: 900, escalated_at: 400 });
    const resolvedAnswer = alert(1, { acked_by: 'ops', acked_at: 800, resolved_at: 950 });
    expect(patchAckAnswer(known, resolvedAnswer)).toEqual({ ...resolvedAnswer, escalated_at: 400 });
    const firing = alert(1);
    expect(patchAckAnswer(firing, answer)).toBe(answer);
  });

  it('keeps a live resolve in every list it patches', () => {
    const before = list(alert(1, { resolved_at: 900 }));
    const answer = alert(1, { acked_by: 'ops', acked_at: 800 });
    expect(withPatchedAlert(before, answer, { firing: false }).items[0]).toMatchObject({
      resolved_at: 900,
      acked_by: 'ops',
    });
  });
});

describe('mergeResolvedIntoHistory', () => {
  // The hub lists alerts by id, newest first (the order they fired, not resolved).
  const pages = () => [
    { items: [alert(20, { resolved_at: 5 }), alert(15, { resolved_at: 5 })], next_cursor: '15' },
    { items: [alert(12, { resolved_at: 5 }), alert(10, { resolved_at: 5 })], next_cursor: '10' },
  ];

  it('puts a resolved alert where the hub would list it', () => {
    const merged = mergeResolvedIntoHistory(pages(), alert(17, { resolved_at: 9 }));
    expect(merged.map((p) => p.items.map((a) => a.id))).toEqual([
      [20, 17, 15],
      [12, 10],
    ]);
    const second = mergeResolvedIntoHistory(pages(), alert(11, { resolved_at: 9 }));
    expect(second.map((p) => p.items.map((a) => a.id))).toEqual([
      [20, 15],
      [12, 11, 10],
    ]);
    const top = mergeResolvedIntoHistory(pages(), alert(30, { resolved_at: 9 }));
    expect(top[0].items.map((a) => a.id)).toEqual([30, 20, 15]);
  });

  it('leaves an alert below the loaded pages to the next page', () => {
    const loaded = pages();
    expect(mergeResolvedIntoHistory(loaded, alert(3, { resolved_at: 9 }))).toBe(loaded);
  });

  it('appends below the last page when there is no next page', () => {
    const last = [{ items: [alert(20, { resolved_at: 5 })], next_cursor: null }];
    expect(mergeResolvedIntoHistory(last, alert(3, { resolved_at: 9 }))[0].items.map((a) => a.id)).toEqual([20, 3]);
    const empty = [{ items: [], next_cursor: null }];
    expect(mergeResolvedIntoHistory(empty, alert(3, { resolved_at: 9 }))[0].items.map((a) => a.id)).toEqual([3]);
  });

  it('replaces a listed alert, and ignores a firing one', () => {
    const loaded = pages();
    const again = mergeResolvedIntoHistory(loaded, alert(12, { resolved_at: 9, title: 'new' }));
    expect(again[1].items[0]).toMatchObject({ id: 12, title: 'new' });
    expect(again[0]).toBe(loaded[0]);
    expect(mergeResolvedIntoHistory(loaded, alert(17))).toBe(loaded);
  });
});
