import { readdirSync, readFileSync } from 'node:fs';
import { join, relative } from 'node:path';

import en from '../en.json';

const ROOT = join(__dirname, '..', '..', '..');
const I18N_DIR = join(ROOT, 'src', 'i18n');
// CJK ideographs, CJK punctuation and full-width forms.
const CJK = /[　-〿㐀-䶿一-鿿＀-￯]/;

function sourceFiles(dir: string, out: string[] = []): string[] {
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const full = join(dir, entry.name);
    if (entry.isDirectory()) {
      if (entry.name === 'node_modules' || entry.name === '__tests__' || full === I18N_DIR) continue;
      sourceFiles(full, out);
    } else if (/\.(ts|tsx)$/.test(entry.name) && !entry.name.endsWith('.d.ts')) {
      out.push(full);
    }
  }
  return out;
}

const files = [...sourceFiles(join(ROOT, 'app')), ...sourceFiles(join(ROOT, 'src'))];

function has(key: string): boolean {
  let node: unknown = en;
  for (const part of key.split('.')) {
    if (typeof node !== 'object' || node === null || !(part in node)) return false;
    node = (node as Record<string, unknown>)[part];
  }
  return typeof node === 'string';
}

describe('source files', () => {
  it('contain no hard-coded CJK text (use the language packs)', () => {
    const offenders: string[] = [];
    for (const file of files) {
      readFileSync(file, 'utf8')
        .split('\n')
        .forEach((line, index) => {
          if (CJK.test(line)) offenders.push(`${relative(ROOT, file)}:${index + 1}`);
        });
    }
    expect(offenders).toEqual([]);
  });

  it('only use language-pack keys that exist', () => {
    const missing: string[] = [];
    // t('area.name') calls, and 'errors.name' literals returned by the error mappers.
    const patterns = [
      /\bt\(\s*['"`]([A-Za-z0-9_.]+)['"`]/g,
      /['"`](errors\.[A-Za-z0-9_]+)['"`]/g,
    ];
    for (const file of files) {
      const text = readFileSync(file, 'utf8');
      for (const pattern of patterns) {
        for (const match of text.matchAll(pattern)) {
          if (!has(match[1])) missing.push(`${relative(ROOT, file)}: ${match[1]}`);
        }
      }
    }
    expect(missing).toEqual([]);
  });
});
