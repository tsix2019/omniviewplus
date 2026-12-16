// Structural checks of luci-app-omniviewplus: the menu points at the view,
// the ACL grants exactly what the page uses, the rpcd plugin offers exactly
// those methods and nothing uses file.exec (phase 3 spec, section 3.2).
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { existsSync, readFileSync, readdirSync } from 'node:fs'

const app = new URL('../', import.meta.url)
const read = (path) => readFileSync(new URL(path, app), 'utf8')
const settings = read('htdocs/luci-static/resources/view/omniviewplus/settings.js')
const plugin = read('root/usr/share/rpcd/ucode/luci.omniviewplus.uc')

// The UCI options of /etc/config/omniviewplus (agent package, 12 options).
const OPTIONS = ['enabled', 'hub', 'token', 'enroll_token', 'name', 'collectors', 'probe_allow', 'probe_write',
  'ca_file', 'github_mirror', 'wan_ping_targets', 'log_level']

function files(dir) {
  const out = []
  for (const entry of readdirSync(new URL(dir, app), { withFileTypes: true })) {
    const path = `${dir}${entry.name}`
    if (entry.isDirectory()) out.push(...files(`${path}/`))
    else out.push(path)
  }
  return out
}

test('the menu entry is Services -> OmniViewPlus and opens the settings view', () => {
  const menu = JSON.parse(read('root/usr/share/luci/menu.d/luci-app-omniviewplus.json'))
  assert.deepEqual(Object.keys(menu), ['admin/services/omniviewplus'])
  const node = menu['admin/services/omniviewplus']
  assert.equal(node.title, 'OmniViewPlus')
  assert.equal(node.action.type, 'view')
  assert.equal(node.action.path, 'omniviewplus/settings')
  assert.ok(existsSync(new URL(`htdocs/luci-static/resources/view/${node.action.path}.js`, app)))
  assert.deepEqual(node.depends.acl, ['luci-app-omniviewplus'])
  assert.deepEqual(node.depends.uci, { omniviewplus: true })
})

test('the ACL grants the UCI config and the two ubus methods, nothing else', () => {
  const acl = JSON.parse(read('root/usr/share/rpcd/acl.d/luci-app-omniviewplus.json'))
  assert.deepEqual(acl, {
    'luci-app-omniviewplus': {
      description: 'Grant access to the OmniViewPlus agent settings',
      read: { ubus: { 'luci.omniviewplus': ['status', 'version'] }, uci: ['omniviewplus'] },
      write: { uci: ['omniviewplus'] },
    },
  })
})

test('the page calls only methods of luci.omniviewplus that the plugin defines', () => {
  const called = [...settings.matchAll(/object:\s*'([^']+)',\s*method:\s*'([^']+)'/g)].map((m) => `${m[1]}.${m[2]}`)
  assert.deepEqual(called.sort(), ['luci.omniviewplus.status', 'luci.omniviewplus.version'])
  assert.match(plugin, /return \{ 'luci\.omniviewplus': methods \};/)
  const methods = [...plugin.matchAll(/^\t(\w+): \{$/gm)].map((m) => m[1])
  assert.deepEqual(methods, ['status', 'version'])
  // Neither method reads its request.
  assert.doesNotMatch(plugin, /request\.|req\.args/)
})

test('no file.exec and no shell built from input', () => {
  for (const [name, text] of [['settings.js', settings], ['luci.omniviewplus.uc', plugin]]) {
    assert.doesNotMatch(text, /file\.exec|'require fs'|fs\.exec/, name)
  }
  assert.doesNotMatch(plugin, /\bsystem\(/)
  // The only command is the fixed version call.
  assert.equal([...plugin.matchAll(/popen\(/g)].length, 1)
  assert.match(plugin, /popen\(AGENT_VERSION_CMD, 'r'\)/)
  assert.match(plugin, /const AGENT_VERSION_CMD = '\/usr\/bin\/ovp-agent version 2>\/dev\/null';/)
})

test('the page never puts status or UCI text into HTML', () => {
  for (const file of files('htdocs/')) {
    const text = read(file)
    assert.doesNotMatch(text, /innerHTML|insertAdjacentHTML|outerHTML|document\.write/, file)
  }
  // Status values go through textContent.
  assert.match(settings, /fields\.error\.textContent = /)
})

test('the status and state file paths are the ones the agent package uses', () => {
  const init = readFileSync(new URL('../omniviewplus-agent/files/omniviewplus.init', app), 'utf8')
  assert.match(plugin, /const STATUS_FILE = '\/var\/run\/ovp-agent\/status\.json';/)
  // The state file holds the device token: only lstat looks at it (P3-u).
  assert.match(plugin, /const STATE_FILE = '\/etc\/omniviewplus\/state\.json';/)
  assert.deepEqual([...plugin.matchAll(/\w+\(STATE_FILE/g)].map((m) => m[0]), ['lstat(STATE_FILE'])
  assert.match(init, /^STATE_DIR=\/etc\/omniviewplus$/m)
  assert.match(init, /\[ ! -s "\$STATE_DIR\/state\.json" \]/)
  // The status file is only read after lstat found a regular file.
  assert.match(plugin, /info\.type != 'file' \|\| info\.size > MAX_STATUS_BYTES/)
  assert.match(init, /^STATUS_FILE=\/var\/run\/ovp-agent\/status\.json$/m)
})

test('the page offers exactly the UCI options of the agent package', () => {
  const config = readFileSync(new URL('../omniviewplus-agent/files/omniviewplus.config', app), 'utf8')
  const inConfig = [...config.matchAll(/^\toption (\w+) /gm)].map((m) => m[1])
  assert.deepEqual(inConfig, OPTIONS)
  // Options come from s.option(form.X, ...) or from the helpers urlOption
  // and tokenOption (a password input), which call s.option themselves.
  const offered = [...settings.matchAll(/(?:s\.option\(form\.\w+|urlOption\(s|tokenOption\(s), '(\w+)'/g)].map((m) => m[1])
  // clients is not in the agent package's file: the optional package
  // omniviewplus-agent-clients adds it.
  assert.deepEqual(offered, [...OPTIONS, 'clients'])
  assert.match(settings, /tokenOption\(s, 'token',/)
  assert.match(settings, /tokenOption\(s, 'enroll_token',/)
})

test('the page polls the status every 5 seconds and links the project', () => {
  assert.match(settings, /poll\.add\(function\(\) \{[\s\S]*?\}, 5\);/)
  assert.match(settings, /util\.REPO_URL/)
  assert.match(settings, /util\.CONTACT_EMAIL/)
})

test('the only e-mail address in the app is the project contact', () => {
  for (const file of files('')) {
    if (file.startsWith('tests/')) continue
    for (const m of read(file).matchAll(/[\w.+-]+@[\w-]+(?:\.[\w-]+)+/g)) {
      assert.equal(m[0], 'tsix2019@gmail.com', file)
    }
  }
})

test('the Makefile builds through luci.mk with the spec dependencies', () => {
  const mk = read('Makefile')
  assert.match(mk, /^LUCI_DEPENDS:=\+omniviewplus-agent \+rpcd-mod-ucode \+luci-base$/m)
  assert.match(mk, /^LUCI_PKGARCH:=all$/m)
  assert.match(mk, /^include \$\(TOPDIR\)\/feeds\/luci\/luci\.mk$/m)
  assert.match(mk, /^PKG_VERSION:=\d+\.\d+\.\d+$/m)
  // rpcd skips a world-writable plugin: the package forces 0644 whatever
  // the umask of the checkout.
  assert.match(mk, /^define Build\/Prepare\/luci-app-omniviewplus$/m)
  assert.match(mk, /chmod 0644 \$\(PKG_BUILD_DIR\)\/root\/usr\/share\/rpcd\/ucode\/luci\.omniviewplus\.uc/)
})

test('the per-client traffic switch appears only with the optional package and asks before it turns on', () => {
  assert.match(settings, /^'require ui';$/m)
  assert.match(settings, /if \(uci\.get\('omniviewplus', 'main', 'clients'\) != null\) \{/)
  assert.match(settings, /s\.option\(form\.Flag, 'clients'/)
  assert.match(settings, /ui\.showModal\(_\('Report per-client traffic\?'\)/)
  assert.match(settings, /el\.setValue\('0'\);/)
  assert.match(settings, /el\.node\.dispatchEvent\(new CustomEvent\('widget-change', \{ bubbles: true \}\)\);/)
})

test('the optional package only adds the switch, off, and removes it again', () => {
  const pkg = new URL('../omniviewplus-agent-clients/', app)
  const mk = readFileSync(new URL('Makefile', pkg), 'utf8')
  const defaults = readFileSync(new URL('files/omniviewplus-clients.defaults', pkg), 'utf8')
  assert.match(mk, /^PKG_NAME:=omniviewplus-agent-clients$/m)
  assert.match(mk, /^PKG_VERSION:=\d+\.\d+\.\d+$/m)
  assert.match(mk, /^  DEPENDS:=\+omniviewplus-agent \+nlbwmon$/m)
  assert.match(mk, /^  PKGARCH:=all$/m)
  // The package installs nothing but the uci-defaults script.
  const installs = [...mk.matchAll(/^\t\$\(INSTALL_(?:BIN|DATA|CONF)\) (\S+) (\S+)$/gm)].map((m) => `${m[1]} ${m[2]}`)
  assert.deepEqual(installs, ['./files/omniviewplus-clients.defaults $(1)/etc/uci-defaults/90-omniviewplus-clients'])
  // It only ever sets the switch to 0, and only when it is missing.
  assert.deepEqual([...defaults.matchAll(/uci -q set (\S+)/g)].map((m) => m[1]), ["omniviewplus.main.clients='0'"])
  assert.match(defaults, /^uci -q get omniviewplus\.main\.clients >\/dev\/null \|\| \{$/m)
  // Removal deletes it again; the image build and upgrades skip that (opkg
  // runs the old prerm on an upgrade, with PKG_UPGRADE=1).
  assert.match(mk, /^\[ -n "\$\$\{IPKG_INSTROOT\}" \] && exit 0$/m)
  assert.match(mk, /^\[ "\$\$\{PKG_UPGRADE\}" = 1 \] && exit 0$/m)
  assert.match(mk, /^uci -q delete omniviewplus\.main\.clients$/m)
  assert.match(mk, /^uci -q commit omniviewplus$/m)
})
