import en from '../en.json';
import zhCN from '../zh-CN.json';

type Tree = { [key: string]: string | Tree };

function flatten(tree: Tree, prefix = ''): Record<string, string> {
  const out: Record<string, string> = {};
  for (const [key, value] of Object.entries(tree)) {
    const path = prefix ? `${prefix}.${key}` : key;
    if (typeof value === 'string') out[path] = value;
    else Object.assign(out, flatten(value, path));
  }
  return out;
}

function placeholders(text: string): string[] {
  return [...text.matchAll(/\{\{\s*(\w+)\s*\}\}/g)].map((m) => m[1]).sort();
}

const enFlat = flatten(en);
const zhFlat = flatten(zhCN);

describe('language packs', () => {
  it('have exactly the same keys', () => {
    expect(Object.keys(zhFlat).sort()).toEqual(Object.keys(enFlat).sort());
  });

  it('have no empty strings', () => {
    for (const [key, value] of [...Object.entries(enFlat), ...Object.entries(zhFlat)]) {
      expect([key, value.trim() === '']).toEqual([key, false]);
    }
  });

  it('use the same placeholders in both languages', () => {
    for (const key of Object.keys(enFlat)) {
      expect([key, placeholders(zhFlat[key] ?? '')]).toEqual([key, placeholders(enFlat[key])]);
    }
  });

  it('name keys as area.name in lowerCamelCase (errors.<hub code> keys keep the hub snake_case)', () => {
    for (const key of Object.keys(enFlat)) {
      expect(key).toMatch(
        key.startsWith('errors.') ? /^errors\.[a-z][a-z0-9_]*$/ : /^[a-z][A-Za-z0-9]*\.[a-z][A-Za-z0-9]*(_one|_other)?$/,
      );
    }
  });
});
