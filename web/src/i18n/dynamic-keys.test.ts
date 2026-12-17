// @vitest-environment node
import { describe, expect, it } from 'vitest'
import { ANOMALY_DIRECTIONS } from '@/models/anomalyRule'
import { DETAIL_KEYS, KINDS as ATTENTION_KINDS, SEVERITIES as ATTENTION_SEVERITIES } from '@/models/attention'
import { BOARD_METRICS } from '@/models/board'
import { byInstallType, DEEP_TABS, grantHintKey } from '@/models/capabilities'
import { CHANNEL_FIELDS, CHANNEL_TYPES, DIGEST_PERIODS, digestLabelKey } from '@/models/channels'
import { WIDGET_TYPES } from '@/models/dashboards'
import { END_REASONS, FAIL_CODES, JOURNAL_END_REASONS, JOURNAL_FAIL_CODES } from '@/models/logStream'
import { WINDOW_SCOPES } from '@/models/maintenance'
import { MOBILE_PLATFORMS } from '@/models/mobilePairing'
import { SORT_KEYS } from '@/models/overview'
import { KINDS, PROBE_STATUSES } from '@/models/probeWizard'
import { INCIDENT_STATUSES, ITEM_TYPES, THEMES } from '@/models/statusPages'
import { FORM_ERRORS as REPORT_FORM_ERRORS, PERIODS as REPORT_PERIODS, REPORT_LOCALE_LABEL_KEYS, REPORT_SCOPES, SEND_NOW_ERRORS } from '@/models/reports'
import { metricLabelKey, RULE_KINDS, RULE_METRICS, SCOPE_TYPES } from '@/models/rules'
import { OIDC_ERROR_CODES, SETTINGS_ERRORS } from '@/models/sso'
import { CYCLE_KINDS, DIRECTIONS } from '@/models/traffic'
import en from './en.json'

type Tree = { [k: string]: string | Tree }

function keys(tree: Tree, prefix = ''): string[] {
  return Object.entries(tree).flatMap(([k, v]) => (typeof v === 'string' ? [`${prefix}${k}`] : keys(v, `${prefix}${k}.`)))
}

const EN = new Set(keys(en as Tree))

describe('keys built at run time', () => {
  it('exist for every key built at run time', () => {
    const need = [
      ...['online', 'offline', 'never'].map((s) => `status.${s}`),
      ...['info', 'warning', 'critical'].map((s) => `severity.${s}`),
      ...['viewer', 'operator', 'admin'].map((r) => `roles.${r}`),
      ...['system', 'light', 'dark'].map((v) => `theme.${v}`),
      ...['binary', 'docker', 'package'].map((v) => `about.install.${v}`),
      ...['read', 'write'].map((v) => `account.scope.${v}`),
      ...['active', 'scheduled', 'ended'].map((v) => `silences.state.${v}`),
      ...WINDOW_SCOPES.map((s) => `maintenance.scope.${s}`),
      ...['scopeValue', 'days', 'start', 'duration', 'tz', 'from', 'until', 'reason'].map((e) => `maintenance.errors.${e}`),
      ...['delay', 'channels'].map((e) => `escalation.errors.${e}`),
      ...['d1h', 'd4h', 'd24h', 'd7d', 'custom'].map((v) => `silences.durations.${v}`),
      ...KINDS.flatMap((k) => [`probeHub.kinds.${k.kind}`, `probeHub.kindHelp.${k.kind}`]),
      ...PROBE_STATUSES.map((s) => `probeHub.status.${s}`),
      ...ATTENTION_KINDS.map((k) => `attention.kinds.${k}`),
      ...ATTENTION_SEVERITIES.map((s) => `attention.group.${s}`),
      ...DETAIL_KEYS,
      ...RULE_KINDS.map((k) => `rules.kind.${k}`),
      ...ANOMALY_DIRECTIONS.flatMap((d) => [`anomaly.directions.${d}`, `anomaly.cond.${d}`]),
      ...SCOPE_TYPES.map((s) => `rules.scope.${s}`),
      ...RULE_METRICS.flatMap((m) => [metricLabelKey(m.metric), `rules.unit.${m.unit}`]),
      ...SORT_KEYS.map((k) => `overview.sort.${k}`),
      ...BOARD_METRICS.map((m) => `board.metric.${m.key}`),
      ...DEEP_TABS.map((k) => `deep.tabs.${k}`),
      ...(['smart', 'containers'] as const).flatMap((k) => ['binary', 'package', 'docker'].map((i) => grantHintKey(k, i))),
      ...['probeHub.wizard.kindNotAvailable', 'probeHub.errors.notAvailable'].flatMap((k) => ['binary', 'package', 'docker'].map((i) => byInstallType(k, i))),
      ...Object.values(END_REASONS).map((k) => `containerLogs.reason.${k}`),
      ...FAIL_CODES.map((c) => `containerLogs.fail.${c}`),
      ...Object.values(JOURNAL_END_REASONS).map((k) => `journal.reason.${k}`),
      ...JOURNAL_FAIL_CODES.map((c) => `journal.fail.${c}`),
      ...['binary', 'package', 'docker'].map((i) => byInstallType('journal.disabled', i)),
      ...CYCLE_KINDS.map((k) => `traffic.form.kinds.${k}`),
      ...DIRECTIONS.map((d) => `traffic.form.directions.${d}`),
      ...['cycleDay', 'cycleDays', 'quota', 'anchor', 'expires', 'tz', 'price', 'iface'].map((e) => `traffic.errors.${e}`),
      ...WIDGET_TYPES.map((w) => `dashboards.types.${w}`),
      ...['tooMany', 'bounds', 'duplicateId', 'badId', 'noDevices', 'tooManyDevices', 'noDevice', 'metric', 'label', 'range', 'group', 'limit', 'text', 'title', 'name'].map((e) => `dashboards.errors.${e}`),
      ...INCIDENT_STATUSES.map((s) => `statusPages.incidentStatus.${s}`),
      ...ITEM_TYPES.map((s) => `statusPages.items.type.${s}`),
      ...THEMES.map((s) => `statusPages.themes.${s}`),
      ...['slug', 'title', 'description', 'domain', 'domainPanel', 'items', 'itemName', 'itemTarget', 'incidentTitle', 'incidentBody', 'conflict', 'limit'].map((e) => `statusPages.errors.${e}`),
      ...OIDC_ERROR_CODES.map((c) => `sso.errors.${c}`),
      ...['unknown', 'link_not_authorized'].map((c) => `sso.errors.${c}`),
      ...SETTINGS_ERRORS.map((e) => `sso.settings.errors.${e}`),
      ...['no_password', 'oidc_disabled', 'oidc_provider_unreachable', 'public_url_required', 'password_login_disabled'].map((c) => `errors.${c}`),
      ...CHANNEL_TYPES.flatMap((c) => [`channels.type.${c}`, `channels.help.${c}`, ...CHANNEL_FIELDS[c].map((f) => `channels.field.${f.key}`)]),
      ...CHANNEL_TYPES.flatMap((c) => CHANNEL_FIELDS[c].flatMap((f) => (f.hintKey ? [f.hintKey] : []))),
      ...DIGEST_PERIODS.map((s) => digestLabelKey(s)),
      ...MOBILE_PLATFORMS.map((p) => `mobileDevices.platform.${p}`),
      ...REPORT_PERIODS.map((p) => `reports.period.${p}`),
      ...REPORT_SCOPES.map((s) => `reports.scopeType.${s}`),
      ...REPORT_FORM_ERRORS.map((e) => `reports.errors.${e}`),
      ...SEND_NOW_ERRORS.map((c) => `reports.sendErrors.${c}`),
      ...Object.values(REPORT_LOCALE_LABEL_KEYS),
      ...['cpu', 'mem', 'disk'].map((k) => `reports.doc.${k}`),
    ]
    expect(need.filter((k) => !EN.has(k))).toEqual([])
  })
})
