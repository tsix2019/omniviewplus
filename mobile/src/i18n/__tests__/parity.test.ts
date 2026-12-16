import en from '../en.json';
import ja from '../ja.json';
import zhCN from '../zh-CN.json';
import zhTW from '../zh-TW.json';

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
  return [...new Set([...text.matchAll(/\{\{\s*(\w+)\s*\}\}/g)].map((m) => m[1]))].sort();
}

const enFlat = flatten(en);
const zhFlat = flatten(zhCN);
// zh-TW and ja may lack keys (i18next falls back to English); ja has no "_one" plural form.
const optional: [string, Record<string, string>][] = [
  ['zh-TW', flatten(zhTW as Tree)],
  ['ja', flatten(ja as Tree)],
];

describe('language packs', () => {
  it('en and zh-CN have exactly the same keys', () => {
    expect(Object.keys(zhFlat).sort()).toEqual(Object.keys(enFlat).sort());
  });

  it('have no empty strings', () => {
    for (const [name, flat] of [['en', enFlat], ['zh-CN', zhFlat], ...optional] as const) {
      for (const [key, value] of Object.entries(flat)) {
        expect([name, key, value.trim() === '']).toEqual([name, key, false]);
      }
    }
  });

  it('use the same placeholders in every language', () => {
    for (const key of Object.keys(enFlat)) {
      expect([key, placeholders(zhFlat[key] ?? '')]).toEqual([key, placeholders(enFlat[key])]);
    }
    for (const [name, flat] of optional) {
      for (const [key, text] of Object.entries(flat)) {
        if (!(key in enFlat)) continue;
        expect([name, key, placeholders(text)]).toEqual([name, key, placeholders(enFlat[key])]);
      }
    }
  });

  it('zh-TW and ja contain no keys English lacks', () => {
    for (const [name, flat] of optional) {
      expect([name, Object.keys(flat).filter((k) => !(k in enFlat))]).toEqual([name, []]);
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
