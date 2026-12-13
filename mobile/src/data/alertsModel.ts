import { isApiError } from '@/api/errors';
import type { Alert, AlertList, Severity } from '@/api/types';

import { replaceAlert } from './live';

// Pure helpers of the alert screens. The role check lives in ./roles.ts and is
// re-exported here so the alert screens import it from one place (416d4a9).
export { canAck } from './roles';

export const SEVERITY_KEYS = {
  info: 'severity.info',
  warning: 'severity.warning',
  critical: 'severity.critical',
} as const satisfies Record<Severity, string>;

export function isAckable(alert: Pick<Alert, 'resolved_at' | 'acked_by'>): boolean {
  return alert.resolved_at === null && alert.acked_by === '';
}

export function findAlert(lists: readonly (AlertList | undefined)[], id: number): Alert | null {
  for (const list of lists) {
    const found = list?.items.find((a) => a.id === id);
    if (found) return found;
  }
  return null;
}

export function alertDurationSeconds(alert: Pick<Alert, 'fired_at' | 'resolved_at'>, now: number): number {
  return Math.max(0, Math.round(((alert.resolved_at ?? now) - alert.fired_at) / 1000));
}

/** The alerts of loaded history pages, in order, each once (pages can overlap after a refetch). */
export function historyItems(pages: readonly AlertList[] | undefined): Alert[] {
  const seen = new Set<number>();
  const items: Alert[] = [];
  for (const page of pages ?? []) {
    for (const alert of page.items) {
      if (seen.has(alert.id)) continue;
      seen.add(alert.id);
      items.push(alert);
    }
  }
  return items;
}

/**
 * True for the hub's answer to an acknowledgement of an alert whose row is
 * gone: 404 not_found, after its device was deleted (the alerts go with it) or
 * the alert was pruned by retention. Resolving never removes the row, and the
 * hub acknowledges a resolved or already acknowledged alert with 200
 * (hub/store/alerts.go AckAlert). The hub never answers 409 here, so a 409 is
 * an ordinary failure.
 */
export function isAlertGone(err: unknown): boolean {
  return isApiError(err) && err.status === 404;
}

function mapListed(list: AlertList, id: number, update: (alert: Alert) => Alert): AlertList {
  const at = list.items.findIndex((a) => a.id === id);
  if (at < 0) return list;
  const before = list.items[at];
  const after = update(before);
  if (after === before) return list;
  const items = list.items.slice();
  items[at] = after;
  return { ...list, items };
}

/** `alert` acknowledged by `by` at `at` (optimistically); the same object when it is not ackable. */
export function ackedCopy(alert: Alert, by: string, at: number): Alert {
  return isAckable(alert) ? { ...alert, acked_by: by, acked_at: at } : alert;
}

/**
 * Undoes ackedCopy after the hub refused it: only while the alert still carries
 * that optimistic acknowledgement, and only its acknowledgement fields, so a
 * resolve or another user's acknowledgement that arrived since stays.
 */
export function unackedCopy(alert: Alert, by: string, at: number): Alert {
  return alert.acked_by === by && alert.acked_at === at ? { ...alert, acked_by: '', acked_at: null } : alert;
}

/** ackedCopy of alert `id` in a list. Same list when it is not listed or not ackable. */
export function withAck(list: AlertList, id: number, by: string, at: number): AlertList {
  return mapListed(list, id, (alert) => ackedCopy(alert, by, at));
}

/** unackedCopy of alert `id` in a list. */
export function revertAck(list: AlertList, id: number, by: string, at: number): AlertList {
  return mapListed(list, id, (alert) => unackedCopy(alert, by, at));
}

/**
 * `next` in place of the cached copy of the same alert. The hub sends its
 * in-memory copy in stream events, which can lack escalated_at; the known
 * time is kept (as the web panel does). It can also lack an acknowledgement:
 * the hub stores one before it updates that copy, so a resolve built in
 * between, arriving after the acknowledgement's answer, carries none. The hub
 * never clears an acknowledgement (another one only replaces it), so a known
 * one is kept when `next` has none.
 */
export function patchListedAlert(known: Alert, next: Alert): Alert {
  let out = next;
  if (next.escalated_at === undefined && known.escalated_at !== undefined) {
    out = { ...out, escalated_at: known.escalated_at };
  }
  if (next.acked_by === '' && known.acked_by !== '') {
    out = { ...out, acked_by: known.acked_by, acked_at: known.acked_at };
  }
  return out;
}

/**
 * The hub's answer to an acknowledgement in place of the cached copy. The hub
 * reads the alert back after writing the acknowledgement, so a resolve that
 * the stream delivered before the answer arrived is newer than the answer: a
 * resolved alert never goes back to firing here.
 */
export function patchAckAnswer(known: Alert, answer: Alert): Alert {
  const next = patchListedAlert(known, answer);
  return known.resolved_at !== null && next.resolved_at === null ? { ...next, resolved_at: known.resolved_at } : next;
}

/**
 * Puts the hub's copy of an alert (an acknowledgement's answer, through
 * patchAckAnswer) into a cached list where it is already listed. A list of firing alerts drops it once it
 * is resolved, and is never extended here: new alerts come from the stream.
 */
export function withPatchedAlert(list: AlertList, alert: Alert, { firing }: { firing: boolean }): AlertList {
  if (firing && alert.resolved_at !== null) {
    return list.items.some((a) => a.id === alert.id)
      ? { ...list, items: list.items.filter((a) => a.id !== alert.id) }
      : list;
  }
  const known = list.items.find((a) => a.id === alert.id);
  return known ? replaceAlert(list, patchAckAnswer(known, alert)) : list;
}

/**
 * Merges an alert that just resolved into loaded history pages without asking
 * the hub. The hub lists alerts by id, newest first, which is the order they
 * fired, not the order they resolved; each page's next_cursor is the id of its
 * last alert. So the alert goes where the hub would list it: into the first
 * page whose last alert has a smaller id. An alert below every loaded page is
 * left to the next page, or appended when there is none. A listed alert is
 * replaced. A firing alert changes nothing. Same array when nothing changes.
 */
export function mergeResolvedIntoHistory(pages: readonly AlertList[], alert: Alert): readonly AlertList[] {
  if (alert.resolved_at === null) return pages;
  for (let i = 0; i < pages.length; i += 1) {
    const page = pages[i];
    const known = page.items.find((a) => a.id === alert.id);
    if (known) return replacePage(pages, i, replaceAlert(page, patchListedAlert(known, alert)));
  }
  for (let i = 0; i < pages.length; i += 1) {
    const page = pages[i];
    const lastId = page.items.length > 0 ? page.items[page.items.length - 1].id : null;
    const isLast = i === pages.length - 1;
    if ((lastId !== null && alert.id > lastId) || (isLast && !page.next_cursor)) {
      const at = page.items.findIndex((a) => a.id < alert.id);
      const items = page.items.slice();
      items.splice(at < 0 ? items.length : at, 0, alert);
      return replacePage(pages, i, { ...page, items });
    }
  }
  return pages;
}

function replacePage(pages: readonly AlertList[], index: number, page: AlertList): readonly AlertList[] {
  if (page === pages[index]) return pages;
  const next = pages.slice();
  next[index] = page;
  return next;
}
