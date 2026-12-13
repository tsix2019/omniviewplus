// Prebuilds the Android project once per channel and checks that
// REQUEST_INSTALL_PACKAGES is declared for "direct" and absent for "store",
// and that the app's backup and device-transfer rules are in place
// (plugins/withAndroidDataRules.js, p4-03 Task 3), and that the media-read
// permissions expo-screen-capture brings are blocked (P4-p).
// Plan 4 (p4-04 Task 1) adds: every Android permission the APK can end up
// with is on the PERMISSIONS list below with its reason; the widgets are
// registered; build.gradle carries the release-signing hook and the
// versionCode derived from OVP_VERSION.
// Fix round 1 (P4-r): SYSTEM_ALERT_WINDOW and AD_ID are blocked, and the iOS
// entitlements are checked with `expo config --type introspect` (which runs
// on Windows too): no push or time-sensitive entitlement unless OVP_IOS_PUSH=1.
// P4-t / P4-u (p4-04): the network security config trusts the system and the
// user CA stores and keeps the manifest's cleartext rule, and Firebase
// Messaging auto-init is off.
// The direct channel runs last so the generated android/ directory is left
// in the default state.
import { execFileSync, execSync } from 'node:child_process';
import { existsSync, readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const manifest = join(root, 'android', 'app', 'src', 'main', 'AndroidManifest.xml');
const PERMISSION = 'android.permission.REQUEST_INSTALL_PACKAGES';
const xmlDir = join(root, 'android', 'app', 'src', 'main', 'res', 'xml');
const buildGradle = join(root, 'android', 'app', 'build.gradle');

// Every permission the app may hold, with the reason. A permission comes from
// the generated app manifest or from the manifest of a native library that
// autolinking compiles in (merged by Gradle); tools:node="remove" markers in
// the app manifest take a library's permission out again. Anything missing
// from this list fails the check, so a new dependency cannot add a permission
// unnoticed. Not covered: permissions that Maven artifacts (Firebase
// Messaging, WorkManager) merge in at Gradle time; those need a Gradle build
// and are on the device checklist.
const PERMISSIONS = {
  'android.permission.INTERNET': 'talk to the hubs (template; expo-file-system)',
  'android.permission.CAMERA': 'scan the pairing QR code (expo-camera, plan 2)',
  'android.permission.USE_BIOMETRIC': 'app lock (expo-local-authentication, P4-h)',
  'android.permission.USE_FINGERPRINT': 'app lock on older Android (expo-local-authentication, P4-h)',
  'android.permission.ACCESS_NETWORK_STATE': 'pause queries while offline (expo-network, plan 3)',
  'android.permission.ACCESS_WIFI_STATE': 'declared by expo-network (plan 3)',
  'android.permission.DETECT_SCREEN_CAPTURE': 'expo-screen-capture registers its Android 14 callback (P4-p)',
  'android.permission.VIBRATE': 'Expo template default; notification vibration',
  'android.permission.POST_NOTIFICATIONS': 'show alert notifications on Android 13+ (expo-notifications, plan 4)',
  'android.permission.RECEIVE_BOOT_COMPLETED':
    'keep notification channels and the widget refresh task after a reboot (expo-notifications, expo-task-manager, plan 4)',
};
const DIRECT_ONLY = { [PERMISSION]: 'install a verified update APK (direct channel only)' };
// Declared by a library but blocked in app.config.ts in both channels.
const BLOCKED = [
  'android.permission.READ_EXTERNAL_STORAGE',
  'android.permission.READ_MEDIA_IMAGES',
  'android.permission.WRITE_EXTERNAL_STORAGE',
  // P4-r: the template's "display over other apps", and the advertising id.
  'android.permission.SYSTEM_ALERT_WINDOW',
  'com.google.android.gms.permission.AD_ID',
];
const WIDGETS = ['OvpStatus', 'OvpDevices', 'OvpAlert'];
const BACKUP_ATTRIBUTES = {
  'android:allowBackup': 'false',
  'android:fullBackupContent': '@xml/ovp_backup_rules',
  'android:dataExtractionRules': '@xml/ovp_data_extraction_rules',
};

// P4-t: only CA trust is widened. Cleartext stays what phases 2 and 3 had
// (android:usesCleartextTraffic="true"), and the network security config,
// which Android 7+ follows instead of that flag, must say the same.
const USES_CLEARTEXT_TRAFFIC = 'true';
const NETWORK_SECURITY_CONFIG = '@xml/ovp_network_security_config';
const TRUST_ANCHORS = ['system', 'user'];
// P4-u: Firebase Messaging registers only when the user turns push on.
const FCM_AUTO_INIT = 'firebase_messaging_auto_init_enabled';

// Problems with the network security config and the cleartext rule.
function networkSecurityProblems(xml) {
  const problems = [];
  const application = /<application\b[^>]*>/.exec(xml)?.[0] ?? '';
  const cleartext = /android:usesCleartextTraffic="([^"]*)"/.exec(application)?.[1];
  if (cleartext !== USES_CLEARTEXT_TRAFFIC) {
    problems.push(`<application> has android:usesCleartextTraffic="${cleartext ?? ''}", expected "${USES_CLEARTEXT_TRAFFIC}" (unchanged)`);
  }
  if (!application.includes(`android:networkSecurityConfig="${NETWORK_SECURITY_CONFIG}"`)) {
    problems.push(`<application> lacks android:networkSecurityConfig="${NETWORK_SECURITY_CONFIG}"`);
  }
  // The template's debug manifests must not bring a config of their own.
  for (const variant of ['debug', 'debugOptimized']) {
    const path = join(root, 'android', 'app', 'src', variant, 'AndroidManifest.xml');
    if (existsSync(path) && readFileSync(path, 'utf8').includes('networkSecurityConfig')) {
      problems.push(`the ${variant} manifest declares a networkSecurityConfig`);
    }
  }
  const path = join(xmlDir, 'ovp_network_security_config.xml');
  if (!existsSync(path)) return [...problems, 'res/xml/ovp_network_security_config.xml is missing'];
  const config = readFileSync(path, 'utf8').replace(/<!--[\s\S]*?-->/g, '');
  const bases = [...config.matchAll(/<base-config\b([^>]*)>([\s\S]*?)<\/base-config>/g)];
  if (bases.length !== 1) return [...problems, `the network security config has ${bases.length} <base-config> elements, expected 1`];
  const permitted = /cleartextTrafficPermitted="([^"]*)"/.exec(bases[0][1])?.[1];
  if (permitted !== cleartext) {
    problems.push(`<base-config> cleartextTrafficPermitted="${permitted ?? ''}" differs from android:usesCleartextTraffic="${cleartext ?? ''}"`);
  }
  const anchors = [...(/<trust-anchors>([\s\S]*?)<\/trust-anchors>/.exec(bases[0][2])?.[1] ?? '').matchAll(/<certificates\b[^>]*src="([^"]+)"[^>]*\/>/g)].map(
    (m) => m[1],
  );
  if (JSON.stringify(anchors) !== JSON.stringify(TRUST_ANCHORS)) {
    problems.push(`the base-config trust anchors are [${anchors.join(', ')}], expected [${TRUST_ANCHORS.join(', ')}]`);
  }
  if (/<(domain-config|pin-set|debug-overrides)\b|overridePins/.test(config)) {
    problems.push('the network security config has domain rules, pins or debug overrides (only CA trust may change)');
  }
  return problems;
}

// Problems with the Firebase Messaging auto-init flag.
function fcmProblems(xml) {
  const tags = [...xml.matchAll(/<meta-data\b[^>]*>/g)].map((m) => m[0]).filter((tag) => tag.includes(`android:name="${FCM_AUTO_INIT}"`));
  if (tags.length !== 1) return [`expected one <meta-data> ${FCM_AUTO_INIT}, found ${tags.length}`];
  if (!tags[0].includes('android:value="false"')) return [`<meta-data> ${FCM_AUTO_INIT} is not "false"`];
  return [];
}

// Problems with the <application> backup attributes and the rule files.
function backupProblems(xml) {
  const problems = [];
  const application = /<application\b[^>]*>/.exec(xml)?.[0] ?? '';
  for (const [name, value] of Object.entries(BACKUP_ATTRIBUTES)) {
    if (!application.includes(`${name}="${value}"`)) problems.push(`<application> lacks ${name}="${value}"`);
  }
  for (const file of ['ovp_backup_rules.xml', 'ovp_data_extraction_rules.xml']) {
    const path = join(xmlDir, file);
    if (!existsSync(path)) {
      problems.push(`res/xml/${file} is missing`);
      continue;
    }
    const rules = readFileSync(path, 'utf8');
    if (!rules.includes('<exclude domain="sharedpref" path="SecureStore"/>')) problems.push(`${file} does not exclude SecureStore`);
    if (/domain="(database|root|file|external)"/.test(rules)) problems.push(`${file} names a domain other than sharedpref`);
    if (file === 'ovp_data_extraction_rules.xml' && !rules.includes('<device-transfer>')) {
      problems.push(`${file} has no <device-transfer> section`);
    }
  }
  return problems;
}

// Permissions the manifest really declares. A <uses-permission> carrying
// tools:node="remove" is a removal marker, not a declaration.
function declaredPermissions(xml) {
  const names = [];
  for (const match of xml.matchAll(/<uses-permission\b[^>]*>/g)) {
    const tag = match[0];
    const name = /android:name="([^"]+)"/.exec(tag)?.[1];
    if (name && !/tools:node="remove"/.test(tag)) names.push(name);
  }
  return names;
}

// Permissions the manifest marks tools:node="remove" (what blockedPermissions emits).
function removedPermissions(xml) {
  const names = [];
  for (const match of xml.matchAll(/<uses-permission\b[^>]*>/g)) {
    const tag = match[0];
    const name = /android:name="([^"]+)"/.exec(tag)?.[1];
    if (name && /tools:node="remove"/.test(tag)) names.push(name);
  }
  return names;
}

// Permissions declared by the main manifests of the native libraries that
// autolinking compiles into the Android app (Expo modules and React Native
// community modules).
function libraryPermissions() {
  const bin = join(root, 'node_modules', 'expo-modules-autolinking', 'bin', 'expo-modules-autolinking.js');
  const run = (command) =>
    JSON.parse(execFileSync(process.execPath, [bin, command, '--platform', 'android', '--json'], { cwd: root, encoding: 'utf8' }));
  const dirs = new Set();
  for (const module of run('resolve').modules) for (const project of module.projects ?? []) dirs.add(project.sourceDir);
  for (const dependency of Object.values(run('react-native-config').dependencies)) {
    if (dependency.platforms?.android?.sourceDir) dirs.add(dependency.platforms.android.sourceDir);
  }
  const names = new Set();
  for (const dir of dirs) {
    const path = join(dir, 'src', 'main', 'AndroidManifest.xml');
    if (existsSync(path)) for (const name of declaredPermissions(readFileSync(path, 'utf8'))) names.add(name);
  }
  return names;
}

// Problems with the permissions the APK can end up with in this channel.
function permissionProblems(channel, result, fromLibraries) {
  const expected = { ...PERMISSIONS, ...(channel === 'direct' ? DIRECT_ONLY : {}) };
  const effective = new Set([...result.declared, ...fromLibraries].filter((name) => !result.removed.includes(name)));
  const problems = [];
  for (const name of [...effective].sort()) {
    if (!(name in expected)) problems.push(`${name} is not on the PERMISSIONS list (add it with a reason, or block it)`);
  }
  for (const name of Object.keys(expected)) {
    if (!effective.has(name)) problems.push(`${name} is expected but no manifest declares it`);
  }
  return problems;
}

// Problems with the widget receivers and build.gradle.
function buildProblems(xml, gradle, versionCode) {
  const problems = [];
  for (const name of WIDGETS) {
    if (!xml.includes(`<meta-data android:name="expo.modules.widgets.NAME" android:value="${name}"/>`)) {
      problems.push(`no widget receiver for ${name}`);
    }
  }
  if (!gradle.includes('// ovp-release-signing')) problems.push('build.gradle lacks the ovp-release-signing hook');
  if (!gradle.includes("System.getenv('OVP_ANDROID_UNSIGNED_RELEASE') == '1' ? null")) {
    problems.push('the release build type cannot be built unsigned');
  }
  if (!new RegExp(`^\\s*versionCode ${versionCode}$`, 'm').test(gradle)) problems.push(`versionCode is not ${versionCode}`);
  return problems;
}

// Note: --clean deletes the (gitignored) android/ directory, so local native edits are lost.
// `version` sets OVP_VERSION; undefined leaves it unset (the 0.0.0 default).
function prebuild(channel, version) {
  const env = { ...process.env, OVP_CHANNEL: channel, CI: '1', EXPO_NO_GIT_STATUS: '1', EXPO_NO_TELEMETRY: '1' };
  if (version === undefined) delete env.OVP_VERSION;
  else env.OVP_VERSION = version;
  execSync('npx expo prebuild --platform android --clean --no-install', { cwd: root, stdio: 'inherit', env });
  const xml = readFileSync(manifest, 'utf8');
  return {
    declared: declaredPermissions(xml),
    removed: removedPermissions(xml),
    backup: backupProblems(xml),
    network: [...networkSecurityProblems(xml), ...fcmProblems(xml)],
    build: buildProblems(xml, readFileSync(buildGradle, 'utf8'), version === undefined ? 1 : 600),
  };
}

let failed = false;

// The store build also checks the release numbering: 0.6.0 is versionCode 600.
const store = prebuild('store', '0.6.0');
if (store.declared.includes(PERMISSION)) {
  console.error(`FAIL store: the manifest declares ${PERMISSION}`);
  failed = true;
} else if (!store.removed.includes(PERMISSION)) {
  console.error(`FAIL store: the manifest has no tools:node="remove" marker for ${PERMISSION}`);
  failed = true;
} else {
  console.log(`ok store: ${PERMISSION} is not declared and is marked for removal`);
}

const direct = prebuild('direct', undefined);
if (direct.declared.includes(PERMISSION)) {
  console.log(`ok direct: ${PERMISSION} is declared`);
} else {
  console.error(`FAIL direct: the manifest does not declare ${PERMISSION}`);
  failed = true;
}

// expo-screen-capture (P4-p) brings media-read permissions the app never uses;
// app.config.ts blocks them in both channels.
// expo-file-system's WRITE_EXTERNAL_STORAGE, SYSTEM_ALERT_WINDOW and AD_ID
// (plan 4, P4-r) are blocked the same way.
for (const [channel, result] of [['store', store], ['direct', direct]]) {
  // The library's permissions merge in at Gradle time, so the app manifest
  // must carry tools:node="remove" markers for them, not merely omit them.
  const leaked = BLOCKED.filter((name) => result.declared.includes(name) || !result.removed.includes(name));
  if (leaked.length === 0) {
    console.log(`ok ${channel}: unused permissions (media, storage, overlay, advertising id) are marked for removal`);
  } else {
    for (const name of leaked) console.error(`FAIL ${channel}: ${name} is declared or not marked for removal`);
    failed = true;
  }
}

for (const [channel, result] of [['store', store], ['direct', direct]]) {
  if (result.backup.length === 0) {
    console.log(`ok ${channel}: backup and device-transfer rules are in place`);
  } else {
    for (const problem of result.backup) console.error(`FAIL ${channel}: ${problem}`);
    failed = true;
  }
}

for (const [channel, result] of [['store', store], ['direct', direct]]) {
  if (result.network.length === 0) {
    console.log(
      `ok ${channel}: system and user CAs are trusted, cleartext is unchanged, Firebase Messaging auto-init is off`,
    );
  } else {
    for (const problem of result.network) console.error(`FAIL ${channel}: ${problem}`);
    failed = true;
  }
}

const fromLibraries = libraryPermissions();
for (const [channel, result] of [['store', store], ['direct', direct]]) {
  const problems = [...permissionProblems(channel, result, fromLibraries), ...result.build];
  if (problems.length === 0) {
    console.log(`ok ${channel}: every permission is on the list, the widgets and release signing are in place`);
  } else {
    for (const problem of problems) console.error(`FAIL ${channel}: ${problem}`);
    failed = true;
  }
}

// iOS entitlements and privacy purpose strings after every config plugin has run (P4-b, P4-r). The
// default is the free-signing configuration the published IPA uses.
const APP_GROUP = 'com.apple.security.application-groups';
const TIME_SENSITIVE = 'com.apple.developer.usernotifications.time-sensitive';
// The iOS part of the config after every config plugin has run.
function iosConfig(iosPush) {
  const env = { ...process.env, CI: '1', EXPO_NO_TELEMETRY: '1' };
  delete env.OVP_APS_ENV;
  if (iosPush) env.OVP_IOS_PUSH = '1';
  else delete env.OVP_IOS_PUSH;
  const out = execSync('npx expo config --type introspect --json', { cwd: root, env, encoding: 'utf8' });
  return JSON.parse(out).ios ?? {};
}
// The privacy purpose strings iOS shows: the camera (pairing QR code) and Face
// ID (app lock), and nothing else. The app never records audio, so the
// microphone string expo-camera adds by default must stay out (review M1).
// expo-dev-launcher also adds NSLocalNetworkUsageDescription with its own text
// and deletes it again in a build phase of every non-debug build when the text
// is still its default, so only that default is let through.
const USAGE_STRINGS = ['NSCameraUsageDescription', 'NSFaceIDUsageDescription'];
const devLauncherOnly = (key, value) =>
  key === 'NSLocalNetworkUsageDescription' && typeof value === 'string' && value.includes('Expo Dev Launcher');
for (const [label, iosPush, expected] of [
  ['default', false, [APP_GROUP]],
  ['OVP_IOS_PUSH=1', true, [APP_GROUP, 'aps-environment', TIME_SENSITIVE]],
]) {
  const ios = iosConfig(iosPush);
  const keys = Object.keys(ios.entitlements ?? {}).sort();
  if (JSON.stringify(keys) === JSON.stringify([...expected].sort())) {
    console.log(`ok ios ${label}: entitlements are ${keys.join(', ')}`);
  } else {
    console.error(`FAIL ios ${label}: entitlements are [${keys.join(', ')}], expected [${expected.join(', ')}]`);
    failed = true;
  }
  const plist = ios.infoPlist ?? {};
  const usage = Object.keys(plist)
    .filter((key) => /^NS[A-Za-z]*UsageDescription$/.test(key) && !devLauncherOnly(key, plist[key]))
    .sort();
  const empty = usage.filter((key) => typeof plist[key] !== 'string' || plist[key].trim() === '');
  if (JSON.stringify(usage) === JSON.stringify([...USAGE_STRINGS].sort()) && empty.length === 0) {
    console.log(`ok ios ${label}: usage strings are ${usage.join(', ')}`);
  } else {
    console.error(
      `FAIL ios ${label}: usage strings are [${usage.join(', ')}]${empty.length ? ` (empty: ${empty.join(', ')})` : ''}, expected [${USAGE_STRINGS.join(', ')}]`,
    );
    failed = true;
  }
}

process.exit(failed ? 1 : 0);
