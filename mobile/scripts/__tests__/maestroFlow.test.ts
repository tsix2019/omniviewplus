// The Maestro smoke flow (maestro/smoke.yaml) can only run on an emulator, which
// is not available here (user decision 2). This keeps it from drifting away from
// the app in the meantime: every text it taps or asserts must be an English
// string of the app, and every id must be a testID that exists in the sources.
import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join } from 'node:path';

const ROOT = join(__dirname, '..', '..');
const flow = readFileSync(join(ROOT, 'maestro', 'smoke.yaml'), 'utf8');
const en: unknown = JSON.parse(readFileSync(join(ROOT, 'src', 'i18n', 'en.json'), 'utf8'));

function collectStrings(node: unknown, into: Set<string>): Set<string> {
  if (typeof node === 'string') into.add(node);
  else if (node !== null && typeof node === 'object') Object.values(node).forEach((v) => collectStrings(v, into));
  return into;
}
const appStrings = collectStrings(en, new Set());

function sourceFiles(dir: string, out: string[] = []): string[] {
  for (const name of readdirSync(dir)) {
    const path = join(dir, name);
    if (name === '__tests__' || name === 'node_modules') continue;
    if (statSync(path).isDirectory()) sourceFiles(path, out);
    else if (/\.tsx$/.test(name)) out.push(path);
  }
  return out;
}
const sources = [...sourceFiles(join(ROOT, 'src')), ...sourceFiles(join(ROOT, 'app'))].map((p) => readFileSync(p, 'utf8')).join('\n');

// Quoted values of the commands that look for text on the screen.
const texts = [...flow.matchAll(/^\s*(?:- )?(?:tapOn|assertVisible|text):\s*"([^"$]+)"\s*$/gm)].map((m) => m[1]);
const ids = [...flow.matchAll(/^\s*(?:- )?id:\s*"([^"]+)"\s*$/gm)].map((m) => m[1]);

describe('maestro/smoke.yaml', () => {
  it('names the app and takes its inputs from the environment', () => {
    expect(flow).toMatch(/^appId: com\.tsix2019\.omniviewplus$/m);
    for (const v of ['HUB_URL', 'USERNAME', 'PASSWORD', 'DEVICE']) expect(flow).toContain('${' + v + '}');
  });

  it('has no credential of its own', () => {
    expect(flow).not.toMatch(/password-\d|ovp_(?:mob|dev|wgt|pat)_/i);
  });

  it('finds texts to check', () => {
    expect(texts.length).toBeGreaterThan(8);
  });

  it.each(texts)('the text "%s" is an English string of the app', (text) => {
    expect(appStrings.has(text)).toBe(true);
  });

  it.each(ids)('the id "%s" is a testID in the app', (id) => {
    const dynamic = id.replace(/-\d+$/, '-');
    const literal = sources.includes(`testID="${id}"`);
    const templated = sources.includes('testID={`' + dynamic + '${');
    expect(literal || templated).toBe(true);
  });

  it('never asks the device to acknowledge anything headlessly (P4-s)', () => {
    const code = flow
      .split('\n')
      .filter((line) => !/^\s*#/.test(line))
      .join('\n');
    expect(code).not.toMatch(/notification|acknowledge|ack-/i);
  });
});
