// Prebuilds the Android project once per channel and checks that
// REQUEST_INSTALL_PACKAGES is declared for "direct" and absent for "store".
// The direct channel runs last so the generated android/ directory is left
// in the default state.
import { execSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const manifest = join(root, 'android', 'app', 'src', 'main', 'AndroidManifest.xml');
const PERMISSION = 'android.permission.REQUEST_INSTALL_PACKAGES';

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

function prebuild(channel) {
  execSync('npx expo prebuild --platform android --clean --no-install', {
    cwd: root,
    stdio: 'inherit',
    env: { ...process.env, OVP_CHANNEL: channel, CI: '1', EXPO_NO_GIT_STATUS: '1', EXPO_NO_TELEMETRY: '1' },
  });
  return declaredPermissions(readFileSync(manifest, 'utf8'));
}

let failed = false;

const store = prebuild('store');
if (store.includes(PERMISSION)) {
  console.error(`FAIL store: the manifest declares ${PERMISSION}`);
  failed = true;
} else {
  console.log(`ok store: ${PERMISSION} is not declared`);
}

const direct = prebuild('direct');
if (direct.includes(PERMISSION)) {
  console.log(`ok direct: ${PERMISSION} is declared`);
} else {
  console.error(`FAIL direct: the manifest does not declare ${PERMISSION}`);
  failed = true;
}

process.exit(failed ? 1 : 0);
