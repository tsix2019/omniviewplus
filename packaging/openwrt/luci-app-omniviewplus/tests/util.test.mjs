// Tests for htdocs/luci-static/resources/omniviewplus/util.js.
// Run: node --test 'packaging/openwrt/luci-app-omniviewplus/tests/*.test.mjs'
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

// LuCI evaluates a module as the body of a function whose parameters are the
// required modules, and instantiates the class it returns. A stand-in
// baseclass whose extend() returns the prototype object gives the same
// property access.
const source = readFileSync(
  new URL('../htdocs/luci-static/resources/omniviewplus/util.js', import.meta.url),
  'utf8',
)
const util = new Function('baseclass', source)({ extend: (proto) => proto })

const ALL = ['host', 'disk', 'diskio', 'net', 'sensors', 'router']

test('the page offers the collectors a router agent registers', () => {
  assert.deepEqual(util.COLLECTORS, ALL)
})

test('parseCollectors reads every form of OVP_COLLECTORS like the agent', () => {
  assert.deepEqual(util.parseCollectors('all'), ALL)
  assert.deepEqual(util.parseCollectors(''), ALL)
  assert.deepEqual(util.parseCollectors(undefined), ALL)
  assert.deepEqual(util.parseCollectors(null), ALL)
  assert.deepEqual(util.parseCollectors(' , '), ALL)
  assert.deepEqual(util.parseCollectors('all,-diskio, -router'), ['host', 'disk', 'net', 'sensors'])
  assert.deepEqual(util.parseCollectors('net,host'), ['host', 'net'])
  assert.deepEqual(util.parseCollectors(['host', 'gpu']), ['host'])
  assert.deepEqual(util.parseCollectors('gpu,smart'), [])
  // Tokens apply left to right, as in agent/collector.Enabled.
  assert.deepEqual(util.parseCollectors('-disk,all'), ALL)
  assert.deepEqual(util.parseCollectors('all,-disk,disk'), ALL)
  assert.deepEqual(util.parseCollectors('host,-host'), [])
  assert.deepEqual(util.parseCollectors('-host,-disk'), [])
})

test('formatCollectors keeps the form of the stored value', () => {
  // "all" form, or nothing stored: all minus the unselected collectors.
  assert.equal(util.formatCollectors(ALL), 'all')
  assert.equal(util.formatCollectors(ALL, 'all'), 'all')
  assert.equal(util.formatCollectors(['router', 'host', 'net', 'sensors'], 'all'), 'all,-disk,-diskio')
  assert.equal(util.formatCollectors([], ''), 'all,-host,-disk,-diskio,-net,-sensors,-router')
  // An explicit list stays an explicit list, so saving the page does not
  // turn on collectors it does not show (gpu, smart, containers ...).
  assert.equal(util.formatCollectors(['net', 'host'], 'host'), 'host,net')
  assert.equal(util.formatCollectors(['host', 'router'], ['host', 'net']), 'host,router')
  // Nothing selected in an explicit list: every collector switched off,
  // never '' (which the agent reads as "all").
  assert.equal(util.formatCollectors([], 'host,net'), '-host,-disk,-diskio,-net,-sensors,-router')
  // Names the page does not know are kept as they were.
  assert.equal(util.formatCollectors(['host'], 'host,gpu,smart'), 'host,gpu,smart')
  assert.equal(util.formatCollectors([], 'gpu'), 'gpu')
  assert.equal(util.formatCollectors(ALL, 'all,-gpu,-containers'), 'all,-gpu,-containers')
  assert.equal(util.formatCollectors(['host'], 'all, -gpu'), 'all,-gpu,-disk,-diskio,-net,-sensors,-router')
  // Tokens before the last "all" have no effect and are dropped.
  assert.equal(util.formatCollectors(ALL, '-gpu,all'), 'all')
  // Selections outside COLLECTORS are ignored.
  assert.equal(util.formatCollectors(['host', 'gpu'], 'host'), 'host')
})

test('parseCollectors(formatCollectors(x)) round-trips', () => {
  const stored = ['all', 'all,-disk', 'host,net', 'router', 'host,gpu', 'all,-gpu', '-host', 'gpu', '']
  const selections = [[], ['host'], ['sensors', 'router'], ALL, ['disk', 'diskio', 'net']]
  for (const prev of stored) {
    for (const sel of selections) {
      assert.deepEqual(util.parseCollectors(util.formatCollectors(sel, prev)), sel, `${prev} / ${sel}`)
    }
  }
})

test('isHTTPURL and panelURL', () => {
  for (const ok of ['http://hub.lan:4399', 'https://mon.example.com/', 'https://mon.example.com/ovp/', ' https://a.b ',
    'http://[fd00::1]:4399', 'https://MON.EXAMPLE.COM']) {
    assert.equal(util.isHTTPURL(ok), true, ok)
  }
  for (const bad of ['', 'mon.example.com', 'ftp://x', 'https://', 'https://a b', 'https:///path', null, 12,
    'https://user@mon.example.com', 'https://user:pass@mon.example.com/', 'javascript:alert(1)',
    // The init script compares the scheme case-sensitively.
    'HTTPS://MON.EXAMPLE.COM', 'Http://hub.lan']) {
    assert.equal(util.isHTTPURL(bad), false, String(bad))
  }
  assert.equal(util.panelURL('https://mon.example.com//'), 'https://mon.example.com')
  assert.equal(util.panelURL(' http://hub.lan:4399/ '), 'http://hub.lan:4399')
  assert.equal(util.panelURL('javascript:alert(1)'), '')
  assert.equal(util.panelURL('https://user:pass@mon.example.com'), '')
  assert.equal(util.panelURL(undefined), '')
})

test('urlProblem tells what is wrong with an address', () => {
  assert.equal(util.urlProblem('https://mon.example.com', true), '')
  assert.equal(util.urlProblem(' http://hub.lan:4399/ ', true), '')
  assert.equal(util.urlProblem('HTTPS://mon.example.com', true), 'case')
  assert.equal(util.urlProblem('Http://hub.lan', false), 'case')
  assert.equal(util.urlProblem('https://u:p@mon.example.com', true), 'userinfo')
  assert.equal(util.urlProblem('https://u:p@mirror.example.com', false), 'userinfo')
  assert.equal(util.urlProblem('u@mirror.example.com', false), 'scheme')
  // Only the hub refuses "@" in the path, as the init script does.
  assert.equal(util.urlProblem('https://mon.example.com/@x', true), 'userinfo')
  assert.equal(util.urlProblem('https://mirror.example.com/@x', false), '')
  assert.equal(util.urlProblem('mon.example.com', true), 'scheme')
  assert.equal(util.urlProblem('ftp://x', true), 'scheme')
  assert.equal(util.urlProblem(null, true), 'scheme')
})

test('isProbeAllow', () => {
  for (const ok of ['local', 'any', 'none', ' none ', '192.168.1.0/24', '10.0.0.1,nas.lan', 'fd00::/8', 'local,10.0.0.0/8']) {
    assert.equal(util.isProbeAllow(ok), true, ok)
  }
  for (const bad of ['', 'local,', 'a b', 'x;rm -rf /', 'none,local', '$(reboot)', null]) {
    assert.equal(util.isProbeAllow(bad), false, String(bad))
  }
})

test('isPingTargets follows the agent: up to 4 IP addresses', () => {
  for (const ok of ['223.5.5.5,1.1.1.1', ' 2606:4700:4700::1111 ,8.8.8.8', '1.1.1.1,', '1.1.1.1,1.1.1.1,2.2.2.2,3.3.3.3,4.4.4.4', '::1', 'ff::1']) {
    assert.equal(util.isPingTargets(ok), true, ok)
  }
  for (const bad of ['', ',', 'dns.example.com', '1.1.1.1;reboot', '256.1.1.1', '0.0.0.0', '224.0.0.1', 'ff02::1', '::',
    '1.1.1.1,2.2.2.2,3.3.3.3,4.4.4.4,5.5.5.5', '1:2:3', 'fe80::1%eth0', '01.1.1.1', 'FF05::2', '1::2::3', '1:2:3:4:5:6:7:8:9', null]) {
    assert.equal(util.isPingTargets(bad), false, String(bad))
  }
})

test('isAbsPath', () => {
  assert.equal(util.isAbsPath('/etc/ssl/certs/hub-ca.pem'), true)
  assert.equal(util.isAbsPath('hub-ca.pem'), false)
  assert.equal(util.isAbsPath('/etc/a b'), false)
  assert.equal(util.isAbsPath(null), false)
})

test('isToken accepts what the init script passes on', () => {
  assert.equal(util.isToken('ovp_dev_AbC-123'), true)
  assert.equal(util.isToken(' ovp_enr_x '), true)
  for (const bad of ['', ' ', "ovp_dev_x'y", 'ovp dev', 'ovp\tdev', null, 42]) {
    assert.equal(util.isToken(bad), false, String(bad))
  }
})

test('hasToken needs at least one token', () => {
  assert.equal(util.hasToken('ovp_dev_x', ''), true)
  assert.equal(util.hasToken(null, 'ovp_enr_x'), true)
  assert.equal(util.hasToken(' ', undefined), false)
})

test('tokenAfterSave: a typed token replaces, an empty field keeps, clearing removes', () => {
  assert.equal(util.tokenAfterSave('ovp_dev_old', '', false), true)
  assert.equal(util.tokenAfterSave('ovp_dev_old', '', true), false)
  assert.equal(util.tokenAfterSave('ovp_dev_old', 'ovp_dev_new', true), true)
  assert.equal(util.tokenAfterSave('', 'ovp_dev_new', false), true)
  assert.equal(util.tokenAfterSave(null, ' ', false), false)
  assert.equal(util.tokenAfterSave(undefined, null, false), false)
})

test('canEnable: a kept token, or an agent that has enrolled already (P3-u)', () => {
  assert.equal(util.canEnable(false, false, false), false)
  assert.equal(util.canEnable(true, false, false), true)
  assert.equal(util.canEnable(false, true, false), true)
  assert.equal(util.canEnable(false, false, true), true)
  assert.equal(util.canEnable('true', false, false), false)
})

test('enrollment: the state file, else a stored device token (I-1)', () => {
  assert.equal(util.enrollment(true, false), 'state')
  assert.equal(util.enrollment(true, true), 'state')
  assert.equal(util.enrollment(false, true), 'token')
  assert.equal(util.enrollment(false, false), '')
  assert.equal(util.enrollment('true', 'yes'), '')
})

test('statusView normalises the ubus reply', () => {
  assert.deepEqual(util.statusView({ running: false }), {
    running: false, connected: false, deviceId: null, version: '', lastError: '', hub: '', enrolled: false,
  })
  assert.equal(util.statusView({ running: false, enrolled: true }).enrolled, true)
  assert.equal(util.statusView({ running: false, enrolled: 'yes' }).enrolled, false)
  assert.deepEqual(
    util.statusView({
      running: true, connected: true, device_id: 12, version: '0.5.0',
      last_error: '', hub: 'https://mon.example.com/', pid: 1234, enrolled: true,
    }),
    { running: true, connected: true, deviceId: 12, version: '0.5.0', lastError: '', hub: 'https://mon.example.com', enrolled: true },
  )
  // A stopped agent is never shown as connected, whatever the file says.
  assert.equal(util.statusView({ running: false, connected: true }).connected, false)
  // rpc.declare resolves with a number when the ubus call fails.
  assert.equal(util.statusView(-1).running, false)
  assert.equal(util.statusView(null).running, false)
  // Odd types are dropped, a hub that is not http(s) gives no link.
  const odd = util.statusView({ running: 'yes', device_id: '12', version: 5, last_error: {}, hub: 'javascript:alert(1)' })
  assert.deepEqual(odd, { running: false, connected: false, deviceId: null, version: '', lastError: '', hub: '', enrolled: false })
  // last_error is returned as text, never interpreted.
  assert.equal(util.statusView({ running: true, last_error: '<img src=x onerror=alert(1)>' }).lastError,
    '<img src=x onerror=alert(1)>')
})

test('project constants match proto/meta', () => {
  assert.equal(util.REPO_URL, 'https://github.com/tsix2019/omniviewplus')
  assert.equal(util.CONTACT_EMAIL, 'tsix2019@gmail.com')
})
