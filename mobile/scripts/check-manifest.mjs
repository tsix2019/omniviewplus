// Prebuilds the Android project once per channel and checks that
// REQUEST_INSTALL_PACKAGES is declared for "direct" and absent for "store",
// and that the app's backup and device-transfer rules are in place
// (plugins/withAndroidDataRules.js, p4-03 Task 3), and that the media-read
// permissions expo-screen-capture brings are blocked (P4-p).
// The direct channel runs last so the generated android/ directory is left
// in the default state.
import { execSync } from 'node:child_process';
import { existsSync, readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const manifest = join(root, 'android', 'app', 'src', 'main', 'AndroidManifest.xml');
const PERMISSION = 'android.permission.REQUEST_INSTALL_PACKAGES';
const xmlDir = join(root, 'android', 'app', 'src', 'main', 'res', 'xml');
const BACKUP_ATTRIBUTES = {
  'android:allowBackup': 'false',
  'android:fullBackupContent': '@xml/ovp_backup_rules',
  'android:dataExtractionRules': '@xml/ovp_data_extraction_rules',
};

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

// Note: --clean deletes the (gitignored) android/ directory, so local native edits are lost.
function prebuild(channel) {
  execSync('npx expo prebuild --platform android --clean --no-install', {
    cwd: root,
    stdio: 'inherit',
    env: { ...process.env, OVP_CHANNEL: channel, CI: '1', EXPO_NO_GIT_STATUS: '1', EXPO_NO_TELEMETRY: '1' },
  });
  const xml = readFileSync(manifest, 'utf8');
  return { declared: declaredPermissions(xml), removed: removedPermissions(xml), backup: backupProblems(xml) };
}

let failed = false;

const store = prebuild('store');
if (store.declared.includes(PERMISSION)) {
  console.error(`FAIL store: the manifest declares ${PERMISSION}`);
  failed = true;
} else if (!store.removed.includes(PERMISSION)) {
  console.error(`FAIL store: the manifest has no tools:node="remove" marker for ${PERMISSION}`);
  failed = true;
} else {
  console.log(`ok store: ${PERMISSION} is not declared and is marked for removal`);
}

const direct = prebuild('direct');
if (direct.declared.includes(PERMISSION)) {
  console.log(`ok direct: ${PERMISSION} is declared`);
} else {
  console.error(`FAIL direct: the manifest does not declare ${PERMISSION}`);
  failed = true;
}

// expo-screen-capture (P4-p) brings media-read permissions the app never uses;
// app.config.ts blocks them in both channels.
const MEDIA = ['android.permission.READ_EXTERNAL_STORAGE', 'android.permission.READ_MEDIA_IMAGES'];
for (const [channel, result] of [['store', store], ['direct', direct]]) {
  // The library's permissions merge in at Gradle time, so the app manifest
  // must carry tools:node="remove" markers for them, not merely omit them.
  const leaked = MEDIA.filter((name) => result.declared.includes(name) || !result.removed.includes(name));
  if (leaked.length === 0) {
    console.log(`ok ${channel}: media-read permissions are marked for removal`);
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

process.exit(failed ? 1 : 0);
