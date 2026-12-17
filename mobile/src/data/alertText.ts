import type { TFunction } from 'i18next';

import type { Alert } from '@/api/types';
import { stripHidden } from '@/format/text';

import { probeKindKey } from './probeModel';

// An alert's detail in the reader's language, built from its structured facts
// (D38, p4-03 preflight B1). A port of web/src/models/alertText.ts: the same
// three kinds, the same fallbacks to the hub's own English `detail`, and the
// same removal of direction controls. Only the keys differ (two-part app keys,
// {{name}} interpolation, a plural for the failure count).

/**
 * Facts come from the hub as JSON; a field of the wrong type counts as missing.
 * Control and format characters (direction controls among them) are dropped:
 * a label or target holding them could make the text read in another order.
 */
function plain(value: unknown): string {
  return typeof value === 'string' ? stripHidden(value) : '';
}

function finite(value: unknown): value is number {
  return typeof value === 'number' && Number.isFinite(value);
}

// One number format per language: building an Intl.NumberFormat is costly, and
// a list phrases many alerts at once.
const formats = new Map<string, (n: number) => string>();

function numberFormat(locale: string): (n: number) => string {
  let format = formats.get(locale);
  if (format === undefined) {
    try {
      const nf = new Intl.NumberFormat(locale, { maximumFractionDigits: 2 });
      format = (n) => nf.format(n);
    } catch {
      // A runtime without Intl: two decimals at most, without trailing zeros.
      format = (n) => Number(n.toFixed(2)).toString();
    }
    formats.set(locale, format);
  }
  return format;
}

/** i18next's t, from useTranslation() or i18n.getFixedT(language). */
export type Translate = TFunction;

/**
 * The alerts of the container default rules (phase 6), as in
 * web/src/models/alertText.ts: the label is the container name, and only the
 * value decides the sentence, so a rule the user edited still reads right.
 * null means the generic metric text.
 */
function containerText(
  metric: string,
  name: string,
  value: number,
  t: Translate,
  num: (value: unknown) => string,
): string | null {
  if (name === '') return null;
  switch (metric) {
    case 'container.crashed':
      return value >= 1 ? t('alerts.textContainerCrashed', { name }) : null;
    case 'container.health':
      return value < 1 ? t('alerts.textContainerUnhealthy', { name }) : null;
    case 'container.restarts_recent':
      return t('alerts.textContainerRestarts', { name, n: num(value) });
    default:
      return null;
  }
}

/**
 * Phrases `alert` in the language `locale` that `t` translates to. Alerts
 * without facts (fired before the hub stored them, or with facts the hub could
 * not read) and kinds the app does not know show the hub's own detail. Every
 * value is plain text: metric, label and probe target come from users or
 * agents, and React Native's Text never interprets markup.
 */
export function alertDetail(alert: Alert, t: Translate, locale: string): string {
  const facts = alert.facts;
  if (facts === null || typeof facts !== 'object') return alert.detail;
  const format = numberFormat(locale);
  const num = (value: unknown) => (finite(value) ? format(value) : '');
  switch (alert.kind) {
    case 'metric': {
      if (!finite(alert.value)) return alert.detail;
      const label = plain(facts.label);
      const container = containerText(plain(facts.metric), label, alert.value, t, num);
      if (container !== null) return container;
      const metric = plain(facts.metric) + (label === '' ? '' : `{${label}}`);
      const seconds = facts.duration_sec;
      const duration = finite(seconds) && seconds > 0 ? t('alerts.textDuration', { n: num(seconds) }) : '';
      return t('alerts.textMetric', {
        metric,
        value: num(alert.value),
        op: plain(facts.op),
        threshold: num(facts.threshold),
        duration,
      });
    }
    case 'offline':
      return t('alerts.textOffline', { gap: num(facts.gap_sec ?? 0), threshold: num(facts.threshold) });
    case 'probe': {
      const kind = plain(facts.probe_kind);
      // Only kinds the app names have a key; any other shows as it is.
      const key = probeKindKey(kind);
      const name = key === null ? kind : t(key);
      const target = plain(facts.probe_target);
      const what = target === '' ? name : `${name} ${target}`;
      const failures = finite(facts.failures) ? facts.failures : 0;
      let text = t('alerts.textProbe', { what, count: failures });
      if (finite(alert.value)) {
        if (kind === 'tls' || kind === 'domain') text += t('alerts.textDaysLeft', { v: num(alert.value) });
        else if (kind === 'icmp') text += t('alerts.textLoss', { v: num(alert.value) });
      }
      return text;
    }
    case 'anomaly': {
      // The value left its usual range (baseline mean +- sensitivity x sigma).
      if (!finite(alert.value) || !finite(facts.lo) || !finite(facts.hi)) return alert.detail;
      const label = plain(facts.label);
      const metric = plain(facts.metric) + (label === '' ? '' : `{${label}}`);
      const seconds = facts.duration_sec;
      const duration = finite(seconds) && seconds > 0 ? t('alerts.textDuration', { n: num(seconds) }) : '';
      return t('alerts.textAnomaly', {
        metric,
        value: num(alert.value),
        lo: num(facts.lo),
        hi: num(facts.hi),
        duration,
      });
    }
    default:
      return alert.detail;
  }
}
