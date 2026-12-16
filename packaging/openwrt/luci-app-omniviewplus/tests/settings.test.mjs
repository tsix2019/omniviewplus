// Behaviour of view/omniviewplus/settings.js with small stand-ins for the
// LuCI modules it requires: token fields never show a stored token, the
// form rules of the page, and status text that never becomes HTML.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const resources = new URL('../htdocs/luci-static/resources/', import.meta.url)
const utilSource = readFileSync(new URL('omniviewplus/util.js', resources), 'utf8')
const viewSource = readFileSync(new URL('view/omniviewplus/settings.js', resources), 'utf8')
const util = new Function('baseclass', utilSource)({ extend: (proto) => proto })

const SECRET = 'ovp_dev_SECRETdeviceTOKEN'
const ENROLL_SECRET = 'ovp_enr_SECRETenrollTOKEN'

// page(config, reply) loads the view with stand-ins and renders it.
async function page(config, reply = { running: false }) {
  const nodes = []
  const E = (tag, attrs, children) => {
    const node = {
      tag, attrs: { ...(attrs ?? {}) }, style: {}, textContent: '',
      children: children == null ? [] : Array.isArray(children) ? children : [children],
      loneString: typeof children === 'string',
      dispatched: [],
      dispatchEvent(ev) { this.dispatched.push(ev.type) },
      setAttribute(k, v) { this.attrs[k] = v },
    }
    if (node.attrs.style === 'display:none') node.style.display = 'none'
    nodes.push(node)
    return node
  }
  const state = { omniviewplus: { main: { ...config } } }
  const uci = {
    load: () => Promise.resolve(),
    get: (c, s, o) => state[c]?.[s]?.[o] ?? null,
    set: (c, s, o, v) => { state[c][s][o] = v },
    unset: (c, s, o) => { delete state[c][s][o] },
  }
  const polls = []
  const poll = { add: (fn, interval) => polls.push({ fn, interval }) }
  const calls = { status: 0, version: 0 }
  const rpc = {
    declare: (o) => () => {
      calls[o.method]++
      return Promise.resolve(o.method === 'status' ? reply : '0.5.0')
    },
  }
  const L = {
    resolveDefault: (p, d) => Promise.resolve(p).catch(() => d),
    toArray: (v) => (Array.isArray(v) ? v : v == null ? [] : String(v).split(/\s+/).filter(Boolean)),
  }
  const form = makeForm(E, uci)
  const view = { extend: (proto) => proto }
  const _ = (s) => s
  // ui: showModal and hideModal record what the page asked for.
  const modal = { open: null, hidden: 0 }
  const ui = {
    showModal: (title, children) => { modal.open = { title, children } },
    hideModal: () => { modal.hidden++; modal.open = null },
  }
  class CustomEvent { constructor(type, init) { this.type = type; this.init = init } }
  const proto = new Function('view', 'form', 'poll', 'rpc', 'uci', 'ui', 'util', 'E', '_', 'L', 'CustomEvent', viewSource)(
    view, form, poll, rpc, uci, ui, util, E, _, L, CustomEvent)
  const data = await proto.load()
  const root = await proto.render(data)
  return { root, nodes, state, polls, calls, modal, form, map: form.lastMap, section: form.lastMap.s }
}

function makeForm(E, uci) {
  const form = {}
  class AbstractValue {
    constructor(section, option, title, description) {
      Object.assign(this, { section, option, title, description, choices: [], rmempty: true })
    }
    value(key, label) { this.choices.push([key, label]) }
    cfgvalue(sid) { return uci.get('omniviewplus', sid, this.option) }
    formvalue(sid) { return this.section.formvalue(sid, this.option) }
    write(sid, value) { uci.set('omniviewplus', sid, this.option, value) }
    remove(sid) { uci.unset('omniviewplus', sid, this.option) }
    // The save decision of CBIAbstractValue.parse in LuCI 24.10.8 and
    // 25.12.6 (form.js) for an active, valid option: an empty value
    // (null or '', compared with ==) is removed, any other value is
    // written when it differs from cfgvalue.
    parse(sid) {
      const cval = this.cfgvalue(sid)
      const fval = this.formvalue(sid)
      if (fval == null || fval == '') {
        if (this.rmempty || this.optional) return this.remove(sid)
        throw new TypeError(`${this.option} must not be empty`)
      }
      if (this.forcewrite || JSON.stringify(cval) !== JSON.stringify(fval)) return this.write(sid, fval)
    }
    renderWidget(sid, index, cfgvalue) { return { placeholder: this.placeholder, value: cfgvalue } }
    checkDepends() { return true }
    // The widget of this option (LuCI: AbstractValue.getUIElement), one per
    // option here; setValue changes it without an event, as in ui.js.
    getUIElement(sid) {
      this.widget ??= { values: [], setValue(v) { this.values.push(v) }, node: E('div', {}, []) }
      return this.widget
    }
  }
  form.Value = class extends AbstractValue {}
  form.Flag = class extends AbstractValue {}
  form.ListValue = class extends AbstractValue {}
  form.MultiValue = class extends AbstractValue {}
  form.NamedSection = class {
    constructor(map, sid) { Object.assign(this, { map, sid, options: {}, form: {}, revalidated: [] }) }
    option(cls, name, title, description) {
      const o = new cls(this, name, title, description)
      this.options[name] = o
      return o
    }
    formvalue(sid, name) { return name in this.form ? this.form[name] : null }
    getUIElement(sid, name) { return { triggerValidation: () => this.revalidated.push(name) } }
  }
  form.Map = class {
    constructor(config, title, description) {
      Object.assign(this, { config, title, description })
      form.lastMap = this
    }
    section(cls, sid) {
      this.s = new cls(this, sid)
      return this.s
    }
    render() { return Promise.resolve(E('div', { class: 'cbi-map' }, [])) }
  }
  return form
}

function find(nodes, pred) {
  return nodes.filter(pred)
}

// Everything the page put into elements: attributes, children, text.
function rendered(nodes) {
  return JSON.stringify(nodes.map((n) => ({ attrs: n.attrs, children: n.children.filter((c) => typeof c !== 'object'), text: n.textContent })))
}

test('a stored token is never put into the page', async () => {
  const p = await page({ enabled: '1', hub: 'https://mon.example.com', token: SECRET, enroll_token: ENROLL_SECRET })
  const s = p.section
  for (const name of ['token', 'enroll_token']) {
    const o = s.options[name]
    assert.equal(o.password, true, name)
    assert.equal(o.cfgvalue('main'), '', name)
    const widget = o.renderWidget('main', 0, o.cfgvalue('main'))
    assert.equal(widget.value, '', name)
    assert.equal(widget.placeholder, 'Stored (hidden); leave empty to keep it', name)
  }
  assert.doesNotMatch(rendered(p.nodes), /SECRET/)
  assert.doesNotMatch(JSON.stringify([p.map.title, p.map.description]), /SECRET/)
})

test('token fields show "not set" when nothing is stored, and offer no remove box', async () => {
  const p = await page({ enabled: '0' })
  const s = p.section
  assert.equal(s.options.token.renderWidget('main', 0, '').placeholder, 'Not set')
  assert.equal(s.options.token_clear.checkDepends('main'), false)
  assert.equal(s.options.enroll_token_clear.checkDepends('main'), false)
})

test('an empty token field keeps the stored token; typing replaces, the box clears', async () => {
  const p = await page({ enabled: '1', hub: 'https://mon.example.com', token: SECRET })
  const s = p.section
  const o = s.options.token
  assert.equal(s.options.token_clear.checkDepends('main'), true)

  s.form.token_clear = '0'
  o.remove('main')
  assert.equal(p.state.omniviewplus.main.token, SECRET)

  o.write('main', ' ovp_dev_new ')
  assert.equal(p.state.omniviewplus.main.token, 'ovp_dev_new')

  s.form.token_clear = '1'
  o.remove('main')
  assert.equal('token' in p.state.omniviewplus.main, false)

  // The remove box itself stores nothing.
  const clear = s.options.token_clear
  assert.equal(clear.cfgvalue('main'), '0')
  clear.write('main', '1')
  clear.remove('main')
  assert.deepEqual(Object.keys(p.state.omniviewplus.main).sort(), ['enabled', 'hub'])
})

test('enabling needs a hub address and a token that is kept after saving', async () => {
  const p = await page({ enabled: '0', hub: '', token: SECRET })
  const s = p.section
  const hub = s.options.hub
  const token = s.options.token
  const enroll = s.options.enroll_token

  s.form = { enabled: '0', token: '', enroll_token: '', token_clear: '0', enroll_token_clear: '0' }
  assert.equal(hub.validate('main', ''), true)
  assert.equal(token.validate('main', ''), true)

  s.form.enabled = '1'
  assert.equal(hub.validate('main', ''), 'Enter the hub address to enable the agent')
  assert.equal(token.validate('main', ''), true) // the stored token is kept
  s.form.token_clear = '1'
  assert.equal(token.validate('main', ''), 'Enter a device token or an enrollment token')
  assert.equal(enroll.validate('main', ''), 'Enter a device token or an enrollment token')
  s.form.enroll_token = 'ovp_enr_x'
  assert.equal(token.validate('main', ''), true)
  assert.equal(enroll.validate('main', 'ovp_enr_x'), true)
  assert.equal(enroll.validate('main', "ovp_enr_x'; reboot"), 'Use only letters, digits, _ and -')

  // Changing one of them validates the others again.
  s.options.enabled.onchange(null, 'main')
  assert.deepEqual(s.revalidated, ['hub', 'token', 'enroll_token'])
  s.options.token_clear.onchange(null, 'main')
  assert.deepEqual(s.revalidated.slice(3), ['hub', 'token', 'enroll_token'])
})

test('the hub address must be http(s) without a user name or password (P3-r)', async () => {
  const p = await page({})
  const hub = p.section.options.hub
  p.section.form = { enabled: '1' }
  assert.equal(hub.validate('main', 'https://mon.example.com'), true)
  assert.equal(hub.validate('main', 'mon.example.com'), 'The address must start with http:// or https://')
  assert.equal(hub.validate('main', 'https://admin:pw@mon.example.com'),
    'The address must not contain a user name or password')
  assert.equal(hub.validate('main', 'https://mon.example.com/@x'),
    'The address must not contain a user name or password')
  hub.write('main', ' https://mon.example.com/ ')
  assert.equal(p.state.omniviewplus.main.hub, 'https://mon.example.com/')
  const mirror = p.section.options.github_mirror
  assert.equal(mirror.validate('main', ''), true)
  assert.equal(mirror.validate('main', 'https://u:p@mirror.example.com'),
    'The address must not contain a user name or password')
  assert.equal(mirror.validate('main', 'mirror.example.com'), 'The address must start with http:// or https://')
  assert.equal(mirror.validate('main', 'https://mirror.example.com/gh/@x'), true)
})

test('an upper-case scheme is refused, as the init script would refuse it', async () => {
  const p = await page({})
  const o = p.section.options
  p.section.form = { enabled: '1' }
  assert.equal(o.hub.validate('main', 'HTTPS://mon.example.com'), 'Write http:// or https:// in lower case')
  assert.equal(o.github_mirror.validate('main', 'Https://mirror.example.com'), 'Write http:// or https:// in lower case')
})

test('saving writes what validation decided for every token field entry', async () => {
  const cases = [
    { typed: '', clear: '0', want: SECRET },
    { typed: '   ', clear: '0', want: SECRET },
    { typed: '\t', clear: '0', want: SECRET },
    { typed: ' ovp_dev_new ', clear: '0', want: 'ovp_dev_new' },
    { typed: '', clear: '1', want: undefined },
    { typed: '  ', clear: '1', want: undefined },
    { typed: 'ovp_dev_new', clear: '1', want: 'ovp_dev_new' },
  ]
  for (const c of cases) {
    for (const name of ['token', 'enroll_token']) {
      const p = await page({ enabled: '1', hub: 'https://mon.example.com', [name]: SECRET })
      const s = p.section
      s.form = { enabled: '1', [name]: c.typed, [`${name}_clear`]: c.clear }
      const label = `${name} ${JSON.stringify(c)}`
      // The same save step LuCI runs: parse() of every option of the section.
      for (const o of Object.values(s.options)) if (o.option.startsWith(name.split('_')[0])) o.parse('main')
      assert.equal(p.state.omniviewplus.main[name], c.want, label)
      assert.equal(util.tokenAfterSave(SECRET, c.typed, c.clear === '1'), c.want !== undefined, label)
    }
  }
})

test('an enrolled agent may be enabled without a token (P3-u)', async () => {
  const p = await page({ enabled: '1', hub: 'https://mon.example.com' }, { running: false, enrolled: true })
  const s = p.section
  s.form = { enabled: '1', token: '', enroll_token: '', token_clear: '0', enroll_token_clear: '0' }
  assert.equal(s.options.token.validate('main', ''), true)
  assert.equal(s.options.enroll_token.validate('main', ''), true)
  assert.ok(p.nodes.some((n) => n.textContent === 'Enrolled: device token saved on this router'))
  // A token typed in must still be a token.
  assert.equal(s.options.token.validate('main', 'a b'), 'Use only letters, digits, _ and -')

  const q = await page({ enabled: '1', hub: 'https://mon.example.com' }, { running: false, enrolled: false })
  q.section.form = { enabled: '1', token: '', enroll_token: '' }
  assert.equal(q.section.options.token.validate('main', ''), 'Enter a device token or an enrollment token')
  assert.ok(q.nodes.some((n) => n.textContent === 'Not enrolled'))
})

// I-1: a router added with a device token has no state file, only the
// token in UCI; the Enrollment row says so instead of "Not enrolled". The
// form still needs the token: clearing it leaves nothing to start with.
test('a stored device token shows as enrolled (I-1)', async () => {
  const p = await page({ enabled: '1', hub: 'https://mon.example.com', token: SECRET }, { running: false, enrolled: false })
  assert.ok(p.nodes.some((n) => n.textContent === 'Enrolled: device token stored in the settings below'))
  assert.ok(!p.nodes.some((n) => n.textContent === 'Not enrolled'))
  assert.ok(!p.nodes.some((n) => n.textContent.includes(SECRET)))
  const s = p.section
  s.form = { enabled: '1', token: '', enroll_token: '', token_clear: '1', enroll_token_clear: '0' }
  assert.equal(s.options.token.validate('main', ''), 'Enter a device token or an enrollment token')

  // An enrollment token alone is not an enrolment yet.
  const q = await page({ enabled: '1', hub: 'https://mon.example.com', enroll_token: ENROLL_SECRET }, { running: false, enrolled: false })
  assert.ok(q.nodes.some((n) => n.textContent === 'Not enrolled'))
})

test('ovp-agent version runs only when the status has no version, never in the poll', async () => {
  const p = await page({}, { running: true, version: '0.5.0' })
  assert.deepEqual(p.calls, { status: 1, version: 0 })
  await p.polls[0].fn()
  await p.polls[0].fn()
  assert.deepEqual(p.calls, { status: 3, version: 0 })

  const q = await page({}, { running: false })
  assert.deepEqual(q.calls, { status: 1, version: 1 })
  assert.ok(q.nodes.some((n) => n.textContent === '0.5.0'))
  await q.polls[0].fn()
  assert.deepEqual(q.calls, { status: 2, version: 1 })
})

test('the other fields use the util checks', async () => {
  const p = await page({})
  const o = p.section.options
  assert.equal(o.probe_allow.validate('main', 'local'), true)
  assert.notEqual(o.probe_allow.validate('main', 'none,any'), true)
  assert.equal(o.wan_ping_targets.validate('main', '223.5.5.5,1.1.1.1'), true)
  assert.notEqual(o.wan_ping_targets.validate('main', 'dns.example.com'), true)
  assert.equal(o.ca_file.validate('main', '/etc/ssl/certs/hub-ca.pem'), true)
  assert.notEqual(o.ca_file.validate('main', 'hub-ca.pem'), true)
  assert.equal(o.probe_write.rmempty, false)
  assert.equal(o.probe_write.default, '0')
  assert.deepEqual(o.log_level.choices.map((c) => c[0]), ['debug', 'info', 'warn', 'error'])
  assert.deepEqual(o.collectors.choices.map((c) => c[0]), util.COLLECTORS)
})

test('collectors keep the form of the stored value and unknown names', async () => {
  const p = await page({ collectors: 'host,net,gpu' })
  const o = p.section.options.collectors
  assert.deepEqual(o.cfgvalue('main'), ['host', 'net'])
  o.write('main', ['host', 'router'])
  assert.equal(p.state.omniviewplus.main.collectors, 'host,router,gpu')
  o.remove('main')
  assert.equal(p.state.omniviewplus.main.collectors, 'gpu')

  const q = await page({ collectors: 'all' })
  q.section.options.collectors.write('main', ['host', 'disk', 'diskio', 'net', 'sensors'])
  assert.equal(q.state.omniviewplus.main.collectors, 'all,-router')
})

test('status text is set as text, and the panel link is http(s) only', async () => {
  const evil = '<img src=x onerror=alert(1)>'
  const p = await page({ hub: 'https://uci.example.com' }, {
    running: true, connected: true, device_id: 7, version: '0.5.0', last_error: evil, hub: 'javascript:alert(1)',
  })
  const texts = p.nodes.map((n) => n.textContent)
  assert.ok(texts.includes(evil))
  assert.ok(texts.includes('Running'))
  assert.ok(texts.includes('Connected'))
  assert.ok(texts.includes('7'))
  // No element got the error as a child, which LuCI's E() would parse as HTML.
  for (const n of p.nodes) assert.ok(!n.children.includes(evil))
  const link = find(p.nodes, (n) => n.tag === 'a' && n.attrs.target === '_blank' && n.attrs.class?.includes('cbi-button'))[0]
  assert.equal(link.attrs.href, 'https://uci.example.com')
  assert.equal(link.attrs.rel, 'noopener noreferrer')

  assert.equal(p.polls.length, 1)
  assert.equal(p.polls[0].interval, 5)
})

test('the footer links the project and the contact address', async () => {
  const p = await page({})
  const hrefs = p.nodes.filter((n) => n.tag === 'a').map((n) => n.attrs.href)
  assert.ok(hrefs.includes('https://github.com/tsix2019/omniviewplus'))
  assert.ok(hrefs.includes('mailto:tsix2019@gmail.com'))
})

// Per-client traffic (optional package omniviewplus-agent-clients).
function modalButton(p, label) {
  const div = p.modal.open.children.find((n) => n.tag === 'div')
  return div.children.find((n) => typeof n === 'object' && n.tag === 'button' && n.children[0] === label)
}

test('the per-client traffic switch shows only while the optional package added its option', async () => {
  const p = await page({ enabled: '1', hub: 'https://mon.example.com' })
  assert.equal('clients' in p.section.options, false)

  for (const value of ['0', '1']) {
    const q = await page({ enabled: '1', hub: 'https://mon.example.com', clients: value })
    const o = q.section.options.clients
    assert.ok(o instanceof q.form.Flag, value)
    assert.equal(o.title, 'Report per-client traffic')
    assert.equal(o.rmempty, false)
    assert.equal(o.default, '0')
    // Saving writes the box as it is, '0' included (rmempty = false).
    q.section.form = { clients: '0' }
    o.parse('main')
    assert.equal(q.state.omniviewplus.main.clients, '0')
  }
})

test('turning per-client traffic on asks first; Cancel unticks the box', async () => {
  const p = await page({ enabled: '1', hub: 'https://mon.example.com', clients: '0' })
  const o = p.section.options.clients

  o.onchange(null, 'main', '0')
  assert.equal(p.modal.open, null)

  o.onchange(null, 'main', '1')
  assert.equal(p.modal.open.title, 'Report per-client traffic?')
  const text = p.modal.open.children.filter((n) => n.tag === 'p').map((n) => n.children.join(''))
  assert.equal(text.length, 3)
  assert.match(text[0], /MAC addresses, their IP addresses and host names/)
  assert.match(text[1], /never appears on public status pages, in the Prometheus export or through MCP/)
  assert.match(text[2], /allowed to monitor/)
  // Text is passed as an array: a lone string would be parsed as HTML.
  for (const n of p.nodes) assert.equal(n.loneString, false, n.tag)

  modalButton(p, 'Cancel').attrs.click()
  assert.deepEqual(o.getUIElement('main').values, ['0'])
  // LuCI learns the new value, so ticking the box again asks again.
  assert.deepEqual(o.getUIElement('main').node.dispatched, ['widget-change'])
  assert.equal(p.modal.open, null)
  assert.equal(p.modal.hidden, 1)

  o.onchange(null, 'main', '1')
  modalButton(p, 'Turn on').attrs.click()
  assert.deepEqual(o.getUIElement('main').values, ['0'])
  assert.equal(p.modal.open, null)
  assert.equal(p.modal.hidden, 2)
})
