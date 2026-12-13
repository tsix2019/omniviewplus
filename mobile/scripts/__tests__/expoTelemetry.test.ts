// Preflight C7: the Expo CLI must never run with telemetry on. Every
// package.json script that calls expo goes through scripts/expo.mjs, and every
// build script that spawns expo itself sets EXPO_NO_TELEMETRY=1.
import { spawnSync } from 'node:child_process';
import { mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

const ROOT = join(__dirname, '..', '..');
const WRAPPER = join(ROOT, 'scripts', 'expo.mjs');

// True when a shell command line runs the Expo CLI directly.
function callsExpoDirectly(command: string): boolean {
  return /(^|[\s;&|(])(?:npx\s+|pnpm\s+(?:exec\s+)?|yarn\s+)?expo(?=\s|$)/.test(command);
}

describe('callsExpoDirectly', () => {
  it.each(['expo start', 'npx expo prebuild --clean', 'pnpm exec expo run:android', 'jest && expo export', 'yarn expo'])(
    'flags %s',
    (command) => expect(callsExpoDirectly(command)).toBe(true),
  );

  it.each(['node scripts/expo.mjs start', 'tsc --noEmit', 'node ../web/scripts/gen-api.mjs --out x', 'expo-doctor-like'])(
    'accepts %s',
    (command) => expect(callsExpoDirectly(command)).toBe(false),
  );
});

describe('package.json scripts', () => {
  const scripts: Record<string, string> = JSON.parse(readFileSync(join(ROOT, 'package.json'), 'utf8')).scripts;

  it('never call expo without the telemetry wrapper', () => {
    const direct = Object.entries(scripts).filter(([, command]) => callsExpoDirectly(command));
    expect(direct).toEqual([]);
  });

  it('route the dev commands through scripts/expo.mjs', () => {
    expect(scripts.start).toBe('node scripts/expo.mjs start --dev-client');
    expect(scripts.android).toBe('node scripts/expo.mjs run:android');
    expect(scripts.ios).toBe('node scripts/expo.mjs run:ios');
  });
});

describe('build scripts', () => {
  const files = readdirSync(join(ROOT, 'scripts')).filter((f) => /\.(mjs|js|cjs|ts)$/.test(f) && f !== 'expo.mjs');

  it.each(files)('%s turns telemetry off whenever it runs expo', (file) => {
    const source = readFileSync(join(ROOT, 'scripts', file), 'utf8');
    const runsExpo = /\bexpo\s+(?:start|run:|prebuild|export|install|config)|['"]expo['"]\s*,/.test(source);
    if (runsExpo) {
      expect(/EXPO_NO_TELEMETRY:\s*'1'|scripts\/expo\.mjs|['"]\.\/expo\.mjs['"]/.test(source)).toBe(true);
    }
  });
});

describe('scripts/expo.mjs', () => {
  it('runs the Expo CLI with EXPO_NO_TELEMETRY=1 and passes the arguments through', () => {
    // A preload module records, for every node process it loads into, the
    // script, its arguments and the telemetry variable.
    const dir = mkdtempSync(join(tmpdir(), 'ovp-expo-wrapper-'));
    try {
      const log = join(dir, 'log.jsonl');
      const preload = join(dir, 'preload.cjs');
      writeFileSync(
        preload,
        `require('fs').appendFileSync(${JSON.stringify(log)}, JSON.stringify({ argv: process.argv.slice(1), telemetry: process.env.EXPO_NO_TELEMETRY ?? null }) + '\\n');`,
      );
      const env: NodeJS.ProcessEnv = { ...process.env, NODE_OPTIONS: `--require ${JSON.stringify(preload)}` };
      delete env.EXPO_NO_TELEMETRY;
      const result = spawnSync(process.execPath, [WRAPPER, '--version'], { cwd: ROOT, env, encoding: 'utf8' });
      expect(result.status).toBe(0);
      // `expo --version` prints the version of the @expo/cli package.
      expect(result.stdout.trim()).toBe(require('@expo/cli/package.json').version);

      const runs: { argv: string[]; telemetry: string | null }[] = readFileSync(log, 'utf8')
        .trim()
        .split('\n')
        .map((line) => JSON.parse(line));
      const cli = runs.find((r) => /expo[\\/]bin[\\/]cli$/.test(r.argv[0]));
      expect(cli).toEqual({ argv: [expect.stringMatching(/cli$/), '--version'], telemetry: '1' });
    } finally {
      rmSync(dir, { recursive: true, force: true });
    }
  }, 30000);
});
