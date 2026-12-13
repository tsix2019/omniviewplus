// Runs the Expo CLI with telemetry turned off (p4-02 preflight C7). Every
// package.json script that calls expo goes through this file, because
// `VAR=1 expo …` does not work in the Windows shell pnpm uses.
//   node scripts/expo.mjs <expo arguments…>
import { spawn } from 'node:child_process';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const cli = require.resolve('expo/bin/cli');

const child = spawn(process.execPath, [cli, ...process.argv.slice(2)], {
  stdio: 'inherit',
  env: { ...process.env, EXPO_NO_TELEMETRY: '1' },
});
child.on('error', (err) => {
  console.error(`expo.mjs: cannot start the Expo CLI: ${err.message}`);
  process.exit(1);
});
child.on('exit', (code, signal) => {
  process.exit(signal ? 1 : (code ?? 1));
});
