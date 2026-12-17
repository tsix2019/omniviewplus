// Structural checks for the documentation pages. This is the "test suite" of the
// docs: it fails when a page is missing in one language, when a configuration key
// from the phase 1 spec is not documented, or when a page shows a foreign email.
// Usage: node scripts/check-docs.mjs   (run from /site; exits 1 on problems)
import { existsSync, readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import {
  GENERIC_INSTALL_PAGES,
  PLATFORM_SECTIONS,
  STATUS_LINE,
  overviewStatus,
  pageLink,
  pageStatus,
  pairProblems,
  platformPageProblems,
  sidebarGroupLinks,
  unlistedInstallPages,
  localePairing,
  withoutLinkTargets,
} from './platform-pages.mjs'
import { JA_REQUIRED, codeBlockProblems, listSitePages, noticeProblems } from './ja-pages.mjs'

const siteDir = resolve(dirname(fileURLToPath(import.meta.url)), '..')

// Platform installation pages (phase 3 spec, section 6): guide/install-<name>.md.
// List a new platform page here. It then has to exist in both languages
// (check 1), to follow the fixed structure (check 6, platform-pages.mjs), and
// to be linked from the installation overview and the sidebar (check 7).
// An install-<name>.md that is neither listed here nor one of the generic
// installation pages is reported.
const PLATFORM_PAGES = [
  // Phase 3, plan 2.
  'guide/install-openwrt.md',
  // Phase 3, plan 3: NAS.
  'guide/install-synology.md',
  'guide/install-qnap.md',
  'guide/install-fnos.md',
  'guide/install-unraid.md',
  'guide/install-casaos.md',
  'guide/install-truenas.md',
  // Phase 3, plan 4.
  'guide/install-proxmox.md',
  'guide/install-kubernetes.md',
  'guide/install-packages.md',
  // Phase 5, plan 3: FreeBSD.
  'guide/install-freebsd.md',
  'guide/install-pfsense-opnsense.md',
]

// Every page must exist at <path> (English) and zh/<path> (Chinese).
const PAGES = [
  'index.md',
  'guide/quick-start.md',
  'guide/install-docker.md',
  'guide/install-script.md',
  'guide/install-overview.md',
  'guide/alerts.md',
  'guide/attention.md',
  'guide/dashboards.md',
  'guide/status-pages.md',
  'guide/sso.md',
  'guide/prometheus.md',
  'guide/update-checks.md',
  'guide/faq.md',
  'reference/hub-config.md',
  'reference/agent-config.md',
  'api/index.md',
  'contact.md',
  // v0.6 (phase 4, plan 4): the phone app and the privacy policy.
  'guide/mobile-app.md',
  'privacy.md',
  // v0.7 (phase 5, plan 1): the read-only MCP server.
  'guide/mcp.md',
  // v0.7 (phase 5, plan 2): periodic reports.
  'guide/reports.md',
  // v0.7 (phase 5, plan 3): per-client traffic on OpenWrt routers.
  'guide/router-clients.md',
  ...PLATFORM_PAGES,
]

// Phase 1 spec, section 8.2.
const HUB_KEYS = [
  'OVP_LISTEN', 'OVP_DATA_DIR', 'OVP_PUBLIC_URL', 'OVP_TLS_CERT', 'OVP_TLS_KEY',
  'OVP_TRUSTED_PROXIES', 'OVP_REPORT_INTERVAL', 'OVP_RETENTION_RAW', 'OVP_RETENTION_1M',
  'OVP_RETENTION_1H', 'OVP_RETENTION_ALERTS', 'OVP_RETENTION_AUDIT', 'OVP_MIN_FREE_MB',
  'OVP_BACKUP_DIR', 'OVP_BACKUP_INTERVAL', 'OVP_BACKUP_KEEP', 'OVP_MASTER_KEY',
  'OVP_UPDATE_CHECK', 'OVP_GITHUB_MIRROR', 'OVP_LOG_LEVEL',
  'listen', 'data_dir', 'public_url', 'tls_cert', 'tls_key', 'trusted_proxies',
  'report_interval', 'retention.raw', 'retention.m1', 'retention.h1', 'retention.alerts',
  'retention.audit', 'min_free_mb', 'backup.dir', 'backup.interval', 'backup.keep',
  'update.check', 'update.github_mirror', 'log_level',
]

// Settings the code has but spec 8.2 does not list (hub/config/config.go): every
// setting except the master key also has a command-line flag, there is a --config
// flag, and OVP_INSTALL_TYPE is read by both binaries. The pages must document them,
// so they are checked together with the spec keys.
const HUB_CODE_EXTRA = [
  'OVP_INSTALL_TYPE', '--config', '--listen', '--data-dir', '--public-url', '--tls-cert',
  '--tls-key', '--trusted-proxies', '--report-interval', '--retention-raw', '--retention-1m',
  '--retention-1h', '--retention-alerts', '--retention-audit', '--min-free-mb', '--backup-dir',
  '--backup-interval', '--backup-keep', '--update-check', '--github-mirror', '--log-level',
  // v0.3 (phase 2, plan 2): probes the hub runs itself.
  'OVP_HUB_PROBE_ALLOW', 'hub_probe_allow', '--hub-probe-allow',
  'OVP_HUB_PROBE_WRITE', 'probe_write', '--probe-write',
  // v0.4 (phase 2, plan 5): S3 backup. The backup.s3.* keys have no flags;
  // s3_allow_http is the opt-in for plain http to a non-loopback endpoint (D27).
  'OVP_BACKUP_S3_ENDPOINT', 'OVP_BACKUP_S3_REGION', 'OVP_BACKUP_S3_BUCKET', 'OVP_BACKUP_S3_PREFIX',
  'OVP_BACKUP_S3_ACCESS_KEY', 'OVP_BACKUP_S3_SECRET_KEY', 'OVP_BACKUP_S3_KEEP',
  'backup.s3.endpoint', 'backup.s3.region', 'backup.s3.bucket', 'backup.s3.prefix',
  'backup.s3.access_key', 'backup.s3.secret_key', 'backup.s3.keep',
  'OVP_S3_ALLOW_HTTP', 's3_allow_http', '--s3-allow-http',
  'backup.s3_upload_fail', 'backup.s3_prune_fail', 'GET /api/v1/system/s3', 'SSL_CERT_FILE',
  'AbortIncompleteMultipartUpload',
  // phase 5, plan 3: the separate retention of per-client router traffic.
  'OVP_RETENTION_CLIENTS', 'retention.clients', '--retention-clients',
]

// Phase 1 spec, section 7.2.
const AGENT_KEYS = [
  'OVP_HUB', 'OVP_TOKEN', 'OVP_TOKEN_FILE', 'OVP_ENROLL_TOKEN', 'OVP_NAME', 'OVP_STATE_DIR',
  'OVP_COLLECTORS', 'OVP_PROBE_ALLOW', 'OVP_CA_FILE', 'OVP_PUBLIC_IP_URL', 'OVP_UPDATE_CHECK',
  'OVP_GITHUB_MIRROR', 'OVP_LOG_LEVEL',
  '--hub', '--token', '--token-file', '--enroll-token', '--name', '--state-dir', '--collectors',
  '--probe-allow', '--ca-file', '--public-ip-url', '--update-check', '--github-mirror', '--log-level',
  'hub', 'token', 'token_file', 'enroll_token', 'name', 'state_dir', 'collectors', 'probe_allow',
  'ca_file', 'public_ip_url', 'update_check', 'github_mirror', 'log_level',
]

// Settings the code has but spec 7.2 does not list (agent/config/config.go),
// including the v0.2 collector settings and the install-only privilege switches.
const AGENT_CODE_EXTRA = [
  'OVP_INSTALL_TYPE', '--config',
  'OVP_DOCKER_HOST', 'OVP_SMARTCTL', 'OVP_CONTAINER_LOGS',
  '--docker-host', '--smartctl', '--container-logs',
  'docker_host', 'smartctl', 'container_logs',
  '--enable-docker', '--enable-smart', 'enable_docker', 'enable_smart',
  // v0.3 (phase 2, plan 2): the local opt-in for write requests in multistep probes.
  'OVP_PROBE_WRITE', '--probe-write', 'probe_write',
  // v0.4 (phase 2, plan 5): the optional local Prometheus endpoint.
  'OVP_METRICS_LISTEN', '--metrics-listen', 'metrics_listen',
  'Host not allowed: scrape by IP, localhost, the machine hostname, or the host in metrics_listen',
  // phase 3, plan 1: the status file and the router collector's WAN ping targets.
  'OVP_STATUS_FILE', '--status-file', 'status_file',
  'OVP_WAN_PING_TARGETS', '--wan-ping-targets', 'wan_ping_targets',
  // phase 5, plan 1: system logs (the systemd journal) and the install-time group grant.
  'OVP_SYSTEM_LOGS', '--system-logs', 'system_logs', '--enable-journal', 'enable_journal',
  'logs.journal', 'journal.logs', 'GET /api/v1/devices/{id}/logs/journal',
  // phase 5, plan 3: per-client traffic on OpenWrt (nlbwmon) and its lease file.
  'OVP_CLIENTS', '--clients', 'clients', 'OVP_CLIENTS_LEASES', '--clients-leases', 'clients_leases',
  'omniviewplus-agent-clients',
]

// Options of hub/installer/install.sh that take no value (the ones with a
// value appear as `--hub <url>` and so on). The v0.2 privilege switches are
// the reason for this list: the install-script page must name all of them.
const INSTALL_SCRIPT_FLAGS = [
  '--no-service', '--enable-docker', '--enable-smart', '--disable-docker', '--disable-smart',
  // phase 5, plan 1: the system log viewer (p5-01).
  '--enable-journal', '--disable-journal',
  '--uninstall', '--insecure-download', '--dry-run', '--probe-write',
  // phase 3, plan 2: OpenWrt (install from the feed or not; remove the configuration too).
  '--no-feed', '--purge',
]

// Phase 1 spec, section 9.3, the v0.3 types (phase 2 spec, section 7.5) and
// the v0.6 phone app channel (phase 4 spec; p4-01 preflight A22).
const CHANNEL_TYPES = [
  'feishu', 'wecom', 'dingtalk', 'bark', 'webhook', 'email', 'telegram', 'ntfy',
  'discord', 'slack', 'gotify', 'serverchan', 'pushplus', 'app',
]

// v0.4 (phase 2, plan 4): the needs-attention kinds (hub/attention), the
// dashboard widget types (hub/dashboard) and the status page facts users
// must find (hub/statuspage): item types, incident states, the rate-limit
// error and the settings custom domains and the rate limit depend on.
const ATTENTION_KINDS = [
  'disk_forecast', 'cert_expiring', 'domain_expiring', 'smart_warning', 'pool_degraded',
  'agent_offline', 'agent_outdated', 'traffic_high', 'pkg_updates', 'firing_alert',
]
const WIDGET_TYPES = ['chart', 'stat', 'status_list', 'alert_list', 'text']
const STATUS_PAGE_TOKENS = [
  'device', 'probe', 'heading',
  'investigating', 'identified', 'monitoring', 'resolved',
  'rate_limited', 'OVP_TRUSTED_PROXIES', 'OVP_PUBLIC_URL', 'X-Forwarded-Host',
]

// v0.4 (phase 2, plan 5): single sign-on and the Prometheus export. The
// settings fields, the routes, the error codes and the audit actions users
// must find, and the Prometheus facts that are easy to get wrong.
const SSO_TOKENS = [
  'enabled', 'issuer', 'client_id', 'client_secret', 'scopes', 'button_label', 'auto_create',
  'default_role', 'role_claim', 'role_map', 'disable_password_login', 'redirect_url',
  'viewer', 'operator', 'none', '********',
  '/api/v1/auth/oidc/start', '/api/v1/auth/oidc/callback', 'GET /api/v1/auth/providers',
  'POST /api/v1/me/oidc/link', 'GET /api/v1/me/oidc', 'DELETE /api/v1/me/oidc',
  'public_url_required', 'oidc_disabled', 'session_required', 'invalid_password', 'invalid_totp',
  'locked', 'rate_limited', 'oidc_provider_unreachable', 'no_password', 'password_login_disabled',
  'flow_expired', 'state_mismatch', 'provider_error', 'invalid_token', 'nonce_mismatch',
  'not_authorized', 'account_disabled', 'subject_in_use',
  'oidc.update', 'login.oidc', 'login.oidc_fail', 'user.oidc_create', 'user.oidc_role',
  'user.oidc_link', 'user.oidc_unlink', 'user.oidc_link_start', 'user.oidc_link_fail',
  '/account?oidc_linked=1', 'GET /api/v1/system/oidc', 'PUT /api/v1/system/oidc',
  'ovp-hub user reset-password <name>',
  'OVP_PUBLIC_URL', 'OVP_TRUSTED_PROXIES', 'HTTPS_PROXY',
]
const PROMETHEUS_TOKENS = [
  'ovp_device_up', 'ovp_probe_up', 'ovp_probe_latency_ms', 'ovp_alerts_firing',
  'token_required', 'honor_timestamps: false', 'sum(ovp_net_rx_total)', 'counter', 'untyped',
]

// v0.2-v0.4 web panel (phase 2, plan 6): the pages users must find, by path.
const PANEL_PATHS = {
  'guide/attention.md': ['/attention'],
  'guide/dashboards.md': ['/dashboards'],
  'guide/status-pages.md': ['/settings/status-pages'],
  'guide/alerts.md': ['/probes'],
}

// Sentences from before plan 6 that said a panel page did not exist yet. The
// panel has these pages now, so none of them may come back.
const STALE_PANEL_TEXT = [
  'The panel does not show the list yet', 'does not have a dashboard editor yet', 'has no editor for status pages yet',
  'come with a later panel update', 'creates one-shot silences only', 'does not show the escalation fields yet',
  'has no traffic page yet', 'through the API for now', 'for now: `POST', 'The panel does not show this yet',
  '面板目前还不显示这份清单', '面板目前还没有看板编辑器', '面板目前还没有状态页编辑器', '随之后的面板更新提供',
  '面板目前只能创建一次性静默', '规则对话框暂时还没有升级字段', '面板暂时没有流量页面', '目前要通过接口创建',
  '目前要通过 [REST API]', '面板目前还不显示这些内容',
  'Operators create these probes through the API (`POST', '这类探测由操作员通过接口创建',
]

// v0.4 (phase 2, plan 7): signed pushed upgrades and the root-owned upgrade
// helper, install-hub.sh's signature check, metrics pages, alert text in the
// reader's language and the trusted-proxies warnings.
const P207_TOKENS = {
  'guide/update-checks.md': [
    'upgrade.signed', 'signature_unavailable', 'signature_mismatch', '<data_dir>/agents/<version>/',
    'ovp-agent_<version>_<os>_<arch>', 'SHA256SUMS.sig', 'relsign check',
  ],
  'guide/install-script.md': [
    'ovp-agent-upgrade.path', 'ovp-agent-upgrade.service', '<state_dir>/upgrade', 'trigger-limit-hit',
    'start-limit-hit', '.ovp-update-*', '-ProbeWrite', '-ProbeWrite:$false', '--version X.Y.Z',
    'openssl pkeyutl -verify -rawin', 'api.github.com',
  ],
  'guide/alerts.md': ['install.locale', 'facts'],
  'guide/dashboards.md': ['/board'],
  'reference/hub-config.md': ['X-Forwarded-For', 'X-Forwarded-Proto'],
  'reference/agent-config.md': ['ovp-agent upgrade-helper', 'OVP_UPGRADE_HELPER'],
  'guide/faq.md': ['OVP_TRUSTED_PROXIES', 'X-Forwarded-For'],
  'api/index.md': ['GET /api/v1/metrics', 'next_cursor', 'GET /api/v1/devices/{id}/metrics', '+5', '007'],
}

// Sentences from before plan 7 that described what v0.4 changed: pushed
// upgrades checked by the hub's sha256 only, install.ps1 without -ProbeWrite,
// install-hub.sh without a signature check.
const STALE_P207_TEXT = [
  'planned to be closed in phase 2', 'has no counterpart of `--probe-write` yet', 'it does not verify `SHA256SUMS.sig`',
  'is checked only against the checksum the hub announces', 'The install scripts and upgrades pushed by the hub do not',
  '计划在第二阶段', '暂时没有与 `--probe-write` 对应的参数', '不校验 `SHA256SUMS.sig`', '从面板推送的升级只按服务端公布的校验和检查',
  '安装脚本和服务端推送的升级不校验',
]

// v0.6 (phase 4, plan 4): the phone app page names every build variable of
// mobile/app.config.ts and plugins/withReleaseSigning.js, and the privacy
// policy names what the offline cache never stores (P4-m, P4-n), the widget
// file left out of Android backup, the Expo telemetry switch and what the
// update check sends.
const MOBILE_APP_TOKENS = [
  'OVP_CHANNEL', 'OVP_VERSION', 'OVP_GOOGLE_SERVICES_FILE', 'OVP_IOS_PUSH', 'OVP_APS_ENV',
  'OVP_ANDROID_UNSIGNED_RELEASE', 'OVP_ANDROID_KEYSTORE', 'OVP_ANDROID_KEYSTORE_PASSWORD',
  'OVP_ANDROID_KEY_ALIAS', 'OVP_ANDROID_KEY_PASSWORD', 'EXPO_NO_TELEMETRY=1', 'OVP_IOS_PUSH=1',
  'mobile/release-cert.sha256', 'OmniViewPlus_<version>_android.apk', 'OmniViewPlus_<version>_ios_unsigned.ipa',
]
const PRIVACY_TOKENS = [
  'ovp.queryCache.v1', 'last_ip', 'params', 'expo.modules.widgets.xml', 'EXPO_NO_TELEMETRY=1',
  'User-Agent: OmniViewPlus', 'ovp-agent update', 'collapse_key', 'OVP_UPDATE_CHECK=false',
]

// v0.7 (phase 5, plan 1): the MCP server. Its tools, the token kinds it
// accepts and refuses, its error codes, audit actions and settings route.
const MCP_TOKENS = [
  'list_devices', 'get_device', 'query_metric', 'list_alerts', 'list_probes', 'get_attention', 'list_metrics',
  '/mcp', 'ovp_pat_…', 'ovp_mob_…', 'ovp_wgt_…', 'mcp.enabled', 'mcp.call', 'mcp.settings',
  'mcp_disabled', 'forbidden_origin', 'too_large', 'GET /api/v1/system/mcp', 'PUT /api/v1/system/mcp',
]

// v0.7 (phase 5, plan 2): anomaly rules (their kind, the field, the refused
// metrics' error, the alert facts) and the new webhook event in the alerts
// guide; the report routes, fields, error codes and audit actions in the
// reports guide.
const ANOMALY_TOKENS = [
  'anomaly', 'direction_both', 'sensitivity', 'mean', 'lo', 'hi', 'mem.usage', 'mem.used', 'report',
  'wan.up', 'wan.mwan3_online', 'smart.health', 'pool.health', 'container.state',
  'uptime', 'net.rx_total', 'net.tx_total', 'smart.power_on_hours', 'smart.reallocated', 'smart.media_errors',
  'smart.wear_pct', 'container.restarts', 'traffic.used', 'traffic.days_left',
]
const REPORT_TOKENS = [
  'GET /api/v1/reports', 'POST /api/v1/reports', 'PUT /api/v1/reports/{id}', 'DELETE /api/v1/reports/{id}',
  'POST /api/v1/reports/{id}/send-now', 'GET /api/v1/reports/{id}/history',
  'weekly', 'monthly', 'send_weekday', 'send_day', 'send_minute', 'tz', 'scope_type', 'scope_value',
  'channel_ids', 'locale', 'en', 'zh-CN', 'enabled', 'last_sent_at', 'app', 'multipart/alternative',
  'rolling_up', 'report_disabled', 'report_changed', 'invalid_schedule', 'rate_limited', 'not_found',
  'report.create', 'report.update', 'report.delete', 'report.send_now', 'OVP_PUBLIC_URL', '/settings/reports',
]

// v0.7 (phase 5, plan 3): per-client router traffic. The package and its
// switch, the metrics, the routes, the error code of read-scope tokens, the
// audit actions, the masking setting and the retention keys users must find.
const CLIENTS_TOKENS = [
  'omniviewplus-agent-clients', 'nlbwmon', 'omniviewplus.main.clients', 'OVP_CLIENTS', 'OVP_CLIENTS_LEASES',
  '/tmp/dhcp.leases', 'client.rx_bps', 'client.tx_bps', 'client.rx_total', 'client.tx_total',
  'GET /api/v1/devices/{id}/clients', 'GET /api/v1/devices/{id}/clients/history?key=&from=&to=',
  'GET /api/v1/system/clients', 'PUT /api/v1/system/clients', 'mask_mac', 'retention_hours',
  'read_only_token', 'not_found', 'clients.view', 'clients.history', 'clients.settings',
  'OVP_RETENTION_CLIENTS', 'retention.clients', '--retention-clients', 'OVP_METRICS_LISTEN',
  'refresh_interval', 'ovp-agent diagnose',
]

// v0.8 (phase 6, plan 1): the container alert metrics, in the alerts guide
// (default rules, anomaly refusals) and in the agent's collector table.
const CONTAINER_ALERT_TOKENS = ['container.crashed', 'container.health', 'container.restarts_recent']

// v0.8 (phase 6, plan 2): alert digests. The field, the event, the setting
// the language comes from, the audit action of a failed digest and the
// route that sets the field.
const DIGEST_TOKENS = ['digest_sec', 'digest', 'install.locale', 'notify.failed', 'PUT /api/v1/channels/{id}']

// Pages that are not platform pages but state their verification status in
// the platform pages' fixed form (p4-04 preflight B6): the first line under a
// "## Verification status" / "## 验证状态" heading, which here need not be the
// last section, in both languages and with the same status.
const STATUS_PAGES = ['guide/mobile-app.md', 'guide/mcp.md', 'guide/reports.md', 'guide/router-clients.md']

// Names that no longer exist. OVP_IOS_PERSONAL_TEAM was replaced by its
// opposite, OVP_IOS_PUSH=1 (decision P4-r): iOS builds leave the push
// entitlements out unless asked.
const STALE_NAMES = ['OVP_IOS_PERSONAL_TEAM']

// The root PRIVACY.md is the English site page with absolute link targets.
const PRIVACY_COPY = ['../PRIVACY.md', 'privacy.md']

const problems = []


function read(page) {
  const p = resolve(siteDir, page)
  return existsSync(p) ? readFileSync(p, 'utf8') : null
}

// 1. Required pages exist in both languages.
for (const page of PAGES) {
  for (const p of [page, `zh/${page}`]) {
    if (read(p) === null) problems.push(`${p}: page is missing`)
  }
}

// 2. No page exists in only one language.
// zh-TW/ is generated from zh/ and skipped by listSitePages (check-dist
// checks the built pages of every language); ja/ pages are optional one by
// one (a warning), except the core pages in JA_REQUIRED (ja-pages.mjs), but
// each translates an English page. Dynamic route templates (ja/[page].md,
// the stubs of untranslated pages) are skipped.
const all = listSitePages(siteDir)
const pairing = localePairing(all, JA_REQUIRED)
const { en } = pairing
problems.push(...pairing.problems)
if (pairing.missingJa.length > 0) {
  console.warn(
    `check-docs: warning: ${pairing.missingJa.length} of ${en.size} English pages have no Japanese page yet ` +
      `(the sidebar links to English, /ja/ shows a stub): ${pairing.missingJa.join(', ')}`,
  )
}

// 2b. Every Japanese page says it is a machine-translated draft (decision 3)
// and keeps the code blocks of its English page.
for (const page of pairing.ja) {
  const text = read(`ja/${page}`)
  for (const problem of noticeProblems(text, page)) problems.push(`ja/${page}: ${problem}`)
  const enText = read(page)
  if (enText !== null) for (const problem of codeBlockProblems(enText, text)) problems.push(`ja/${page}: ${problem}`)
}

// 3. Every key, flag and channel type appears as inline code in both languages.
function requireCode(page, tokens) {
  for (const p of [page, `zh/${page}`]) {
    const text = read(p)
    if (text === null) continue
    for (const t of tokens) {
      if (!text.includes(`\`${t}\``)) problems.push(`${p}: \`${t}\` is not documented`)
    }
  }
}
requireCode('reference/hub-config.md', [...HUB_KEYS, ...HUB_CODE_EXTRA])
requireCode('reference/agent-config.md', [...AGENT_KEYS, ...AGENT_CODE_EXTRA])
requireCode('guide/alerts.md', CHANNEL_TYPES)
requireCode('guide/install-script.md', INSTALL_SCRIPT_FLAGS)
requireCode('guide/attention.md', ATTENTION_KINDS)
requireCode('guide/dashboards.md', WIDGET_TYPES)
requireCode('guide/status-pages.md', STATUS_PAGE_TOKENS)
requireCode('guide/sso.md', SSO_TOKENS)
requireCode('guide/prometheus.md', PROMETHEUS_TOKENS)
for (const [page, paths] of Object.entries(PANEL_PATHS)) requireCode(page, paths)
for (const [page, tokens] of Object.entries(P207_TOKENS)) requireCode(page, tokens)
requireCode('guide/mobile-app.md', MOBILE_APP_TOKENS)
requireCode('privacy.md', PRIVACY_TOKENS)
requireCode('guide/mcp.md', MCP_TOKENS)
requireCode('guide/alerts.md', ANOMALY_TOKENS)
requireCode('guide/alerts.md', DIGEST_TOKENS)
requireCode('guide/reports.md', REPORT_TOKENS)
requireCode('guide/router-clients.md', CLIENTS_TOKENS)
requireCode('guide/alerts.md', [...CONTAINER_ALERT_TOKENS, 'docker stop', 'docker rm', '0', '137', '143'])
requireCode('reference/agent-config.md', CONTAINER_ALERT_TOKENS)

// 4. The only real email address on the site is the project contact address.
// The root PRIVACY.md is held to the same rule: check 9 compares it with the
// site page without its link targets, so a mailto: target is checked here.
const meta = JSON.parse(readFileSync(resolve(siteDir, 'meta.json'), 'utf8'))
const emailRe = /[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}/g
for (const p of [...all, PRIVACY_COPY[0]]) {
  if (read(p) === null) continue // a missing PRIVACY.md is reported by check 9
  for (const m of read(p).matchAll(emailRe)) {
    const addr = m[0]
    if (addr === meta.contactEmail || /@(.+\.)?example\.(com|org|net)$/.test(addr)) continue
    problems.push(`${p}: unexpected email address ${addr}`)
  }
}

// 5. No page still says that the panel lacks a page it has.
for (const p of all) {
  const text = read(p)
  for (const t of [...STALE_PANEL_TEXT, ...STALE_P207_TEXT]) if (text.includes(t)) problems.push(`${p}: still says "${t}"`)
  for (const t of STALE_NAMES) if (text.includes(t)) problems.push(`${p}: names ${t}, which no longer exists`)
}

// 6. Platform installation pages share a fixed structure and state their
// verification status in a fixed form; the English and the Chinese page have
// identical code blocks and the same status (platform-pages.mjs).
// An unlisted platform page is reported and still checked.
const unlisted = unlistedInstallPages([...en], PLATFORM_PAGES)
for (const p of unlisted) {
  problems.push(`${p}: an installation page for one platform must be listed in PLATFORM_PAGES (check-docs.mjs)`)
}
const platformPages = [...PLATFORM_PAGES, ...unlisted].sort()
for (const page of platformPages) {
  for (const [lang, p] of [['en', page], ['zh', `zh/${page}`]]) {
    const text = read(p)
    if (text === null) continue // reported by check 1
    for (const problem of platformPageProblems(text, lang)) problems.push(`${p}: ${problem}`)
  }
  const enText = read(page)
  const zhText = read(`zh/${page}`)
  if (enText !== null && zhText !== null) {
    for (const problem of pairProblems(enText, zhText)) problems.push(`zh/${page}: ${problem}`)
  }
}

// 7. The installation overview links every installation page, its Status
// column repeats each platform page's verification status, and the sidebar
// group "Installation" lists the overview and every platform page, in
// both languages, so that a new platform page cannot be left out of either.
const SIDEBARS = {
  en: ['.vitepress/locales/en.ts', 'Installation'],
  zh: ['.vitepress/locales/zh.ts', '安装'],
}
const OVERVIEW = 'guide/install-overview.md'
for (const lang of ['en', 'zh']) {
  const overview = lang === 'en' ? OVERVIEW : `zh/${OVERVIEW}`
  const text = read(overview)
  if (text !== null) {
    // null is reported by check 1
    for (const page of [...GENERIC_INSTALL_PAGES.filter((p) => p !== OVERVIEW), ...platformPages]) {
      const link = pageLink(page, lang)
      if (!text.includes(`](${link})`)) problems.push(`${overview}: does not link the installation page ${link}`)
    }
    // The Status cell of each platform row repeats the page's status line.
    for (const page of platformPages) {
      const link = pageLink(page, lang)
      const pageText = read(lang === 'en' ? page : `zh/${page}`)
      const want = pageText === null ? null : pageStatus(pageText, lang)
      if (want === null) continue // reported by checks 1 and 6
      const got = overviewStatus(text, link, lang)
      if (got !== want) {
        problems.push(`${overview}: the status of ${link} in the support matrix is "${got ?? '(no row)'}", the page says "${want}"`)
      }
    }
  }
  const [file, title] = SIDEBARS[lang]
  const links = sidebarGroupLinks(read(file) ?? '', title)
  if (links === null) {
    problems.push(`${file}: the sidebar has no group "${title}"`)
    continue
  }
  for (const page of [OVERVIEW, ...platformPages]) {
    const link = pageLink(page, lang)
    if (!links.includes(link)) problems.push(`${file}: the sidebar group "${title}" does not list ${link}`)
  }
}

// 8. Pages with a verification status state it in the fixed form under
// "## Verification status" / "## 验证状态", the same in both languages.
for (const page of STATUS_PAGES) {
  const got = {}
  for (const [lang, p] of [['en', page], ['zh', `zh/${page}`]]) {
    const text = read(p)
    if (text === null) continue // reported by check 1
    got[lang] = pageStatus(text, lang)
    if (got[lang] === null) {
      const heading = PLATFORM_SECTIONS[lang][PLATFORM_SECTIONS[lang].length - 1]
      problems.push(`${p}: the first line under "## ${heading}" must be ${STATUS_LINE[lang].text}`)
    }
  }
  if (got.en && got.zh && (got.en === 'Not verified') !== (got.zh === '未验证')) {
    problems.push(`zh/${page}: the verification status ("${got.zh}") does not match the English page ("${got.en}")`)
  }
}

// 9. The root PRIVACY.md says exactly what the site's privacy page says; only
// link targets may differ (the site links its own pages relatively).
{
  const [rootName, sitePage] = PRIVACY_COPY
  const root = read(rootName)
  const page = read(sitePage)
  if (root === null) problems.push('PRIVACY.md (repository root) is missing')
  else if (page !== null && withoutLinkTargets(root) !== withoutLinkTargets(page)) {
    problems.push(`PRIVACY.md and site/${sitePage} differ (only link targets may differ)`)
  }
}

// 10. The sidebar has a "Mobile app" group with the app page and the policy.
for (const [lang, file, title] of [['en', '.vitepress/locales/en.ts', 'Mobile app'], ['zh', '.vitepress/locales/zh.ts', '手机 App']]) {
  const links = sidebarGroupLinks(read(file) ?? '', title)
  if (links === null) {
    problems.push(`${file}: the sidebar has no group "${title}"`)
    continue
  }
  for (const page of ['guide/mobile-app.md', 'privacy.md']) {
    const link = pageLink(page, lang)
    if (!links.includes(link)) problems.push(`${file}: the sidebar group "${title}" does not list ${link}`)
  }
}

if (problems.length > 0) {
  for (const p of problems) console.error(`check-docs: ${p}`)
  console.error(`check-docs: ${problems.length} problem(s)`)
  process.exit(1)
}
console.log(`check-docs: OK (${all.length} pages, ${PAGES.length} required per language, ${JA_REQUIRED.length} in Japanese)`)
