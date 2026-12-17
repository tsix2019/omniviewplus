import type { Alert } from '@/api/types'
import { KINDS } from '@/models/probeWizard'

// Direction controls (LRM, RLM, ALM, the embeddings, overrides and isolates):
// a label or target holding them could make the text read in another order.
const BIDI = /[\u061c\u200e\u200f\u202a-\u202e\u2066-\u2069]/g

function plain(s: string | undefined): string {
  return (s ?? '').replace(BIDI, '')
}

// One number format per locale: building an Intl.NumberFormat is costly, and
// a table phrases many alerts at once.
const formats = new Map<string, Intl.NumberFormat>()

function numberFormat(locale: string): Intl.NumberFormat {
  let nf = formats.get(locale)
  if (nf === undefined) {
    nf = new Intl.NumberFormat(locale, { maximumFractionDigits: 2 })
    formats.set(locale, nf)
  }
  return nf
}

// Translate is the part of vue-i18n's t that alertDetail uses: a key and its
// named values. Both useI18n().t and i18n.global.t fit it.
export type Translate = (key: string, named: Record<string, unknown>) => string

// containerText phrases the alerts of the container default rules (phase 6):
// "Container web exited abnormally" says more than "container.crashed{web} = 1".
// The label is the container name. Only the value decides the sentence, so a
// rule the user edited (another operator or threshold) still reads right; a
// value the sentence does not fit gets the generic text (null).
function containerText(metric: string, name: string, value: number, t: Translate, num: (v: number) => string): string | null {
  if (name === '') return null
  switch (metric) {
    case 'container.crashed':
      return value >= 1 ? t('alerts.text.containerCrashed', { name }) : null
    case 'container.health':
      return value < 1 ? t('alerts.text.containerUnhealthy', { name }) : null
    case 'container.restarts_recent':
      return t('alerts.text.containerRestarts', { name, n: num(value) })
    default:
      return null
  }
}

// alertDetail phrases an alert's detail in the reader's language from its
// structured facts (D38). Alerts fired before the hub stored facts, and kinds
// this panel does not know, show the hub's own English detail. Every value
// is interpolated as text: metric, label and probe target come from users or
// agents, so the result must only ever be rendered with {{ }}.
export function alertDetail(a: Alert, t: Translate, locale: string): string {
  const f = a.facts
  if (f === null) return a.detail
  const nf = numberFormat(locale)
  const num = (v: number | null | undefined) => (v === null || v === undefined ? '' : nf.format(v))
  // metric, anomaly: how long the condition had to hold; nothing for 0.
  const duration = f.duration_sec ? t('alerts.text.duration', { n: num(f.duration_sec) }) : ''
  switch (a.kind) {
    case 'metric': {
      if (a.value === null) return a.detail
      const label = plain(f.label)
      const container = containerText(plain(f.metric), label, a.value, t, num)
      if (container !== null) return container
      const metric = plain(f.metric) + (label === '' ? '' : `{${label}}`)
      return t('alerts.text.metric', { metric, value: num(a.value), op: f.op ?? '', threshold: num(f.threshold), duration })
    }
    case 'offline':
      return t('alerts.text.offline', { gap: num(f.gap_sec ?? 0), threshold: num(f.threshold) })
    case 'probe': {
      const kind = plain(f.probe_kind)
      // Only kinds this panel names have a key; any other shows as it is.
      const name = KINDS.some((k) => k.kind === kind) ? t(`probeHub.kinds.${kind}`, {}) : kind
      const target = plain(f.probe_target)
      const what = target === '' ? name : `${name} ${target}`
      let text = t('alerts.text.probe', { what, n: num(f.failures ?? 0) })
      if (a.value !== null) {
        if (kind === 'tls' || kind === 'domain') text += t('alerts.text.daysLeft', { v: num(a.value) })
        else if (kind === 'icmp') text += t('alerts.text.loss', { v: num(a.value) })
      }
      return text
    }
    case 'anomaly': {
      // The value left its usual range, baseline mean -+ sensitivity x sigma.
      const known = (v: number | null | undefined): v is number => typeof v === 'number' && Number.isFinite(v)
      if (!known(a.value) || !known(f.lo) || !known(f.hi) || !known(f.mean) || !known(f.sensitivity)) return a.detail
      const label = plain(f.label)
      const metric = plain(f.metric) + (label === '' ? '' : `{${label}}`)
      return t('alerts.text.anomaly', {
        metric, value: num(a.value), lo: num(f.lo), hi: num(f.hi), duration, mean: num(f.mean), sensitivity: num(f.sensitivity),
      })
    }
    default:
      return a.detail
  }
}
