import { readdirSync, readFileSync } from 'node:fs';
import { join, relative } from 'node:path';

import en from '../en.json';
import zhCN from '../zh-CN.json';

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

function lookup(key: string): unknown {
  let node: unknown = en;
  for (const part of key.split('.')) {
    if (typeof node !== 'object' || node === null || !(part in node)) return undefined;
    node = (node as Record<string, unknown>)[part];
  }
  return node;
}

function isPlural(key: string): boolean {
  return typeof lookup(key) !== 'string' && typeof lookup(`${key}_other`) === 'string';
}

function has(key: string): boolean {
  return typeof lookup(key) === 'string' || isPlural(key);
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
      /\bt\(\s*['"`]([A-Za-z0-9_.]+)['"`]([^)]*)/g,
      /['"`](errors\.[A-Za-z0-9_]+)['"`]/g,
    ];
    for (const file of files) {
      const text = readFileSync(file, 'utf8');
      for (const pattern of patterns) {
        for (const match of text.matchAll(pattern)) {
          if (!has(match[1])) missing.push(`${relative(ROOT, file)}: ${match[1]}`);
          // A plural key is stored as <key>_one/_other and must be called with { count }.
          else if (isPlural(match[1]) && !/\bcount\b/.test(match[2] ?? '')) {
            missing.push(`${relative(ROOT, file)}: ${match[1]} needs a count`);
          }
        }
      }
    }
    expect(missing).toEqual([]);
  });

  it('give every plural key both _one and _other in both packs', () => {
    const problems: string[] = [];
    for (const [name, pack] of [['en', en], ['zh-CN', zhCN]] as const) {
      const walk = (node: Record<string, unknown>, path: string) => {
        for (const [k, v] of Object.entries(node)) {
          const full = path ? `${path}.${k}` : k;
          if (typeof v === 'object' && v !== null) walk(v as Record<string, unknown>, full);
          else if (k.endsWith('_one') && !(`${k.slice(0, -4)}_other` in node)) problems.push(`${name}: ${full}`);
          else if (k.endsWith('_other') && !(`${k.slice(0, -6)}_one` in node)) problems.push(`${name}: ${full}`);
        }
      };
      walk(pack as Record<string, unknown>, '');
    }
    expect(problems).toEqual([]);
  });
});
