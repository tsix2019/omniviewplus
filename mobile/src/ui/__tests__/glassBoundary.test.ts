import { readdirSync, readFileSync } from 'node:fs';
import { join, relative } from 'node:path';

const ROOT = join(__dirname, '..', '..', '..');
const ALLOWED = join('src', 'ui', 'Glass.tsx');
const GLASS_IMPORT = /(?:from\s+|require\(\s*)['"](?:expo-glass-effect|expo-blur)['"]/;

function sourceFiles(dir: string, out: string[] = []): string[] {
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const full = join(dir, entry.name);
    if (entry.isDirectory()) {
      if (entry.name === 'node_modules' || entry.name === '__tests__') continue;
      sourceFiles(full, out);
    } else if (/\.(ts|tsx)$/.test(entry.name) && !entry.name.endsWith('.d.ts')) {
      out.push(full);
    }
  }
  return out;
}

describe('glass boundary (spec 7.1)', () => {
  it('only src/ui/Glass.tsx imports expo-glass-effect or expo-blur', () => {
    const offenders = [...sourceFiles(join(ROOT, 'app')), ...sourceFiles(join(ROOT, 'src'))]
      .map((file) => relative(ROOT, file))
      .filter((file) => file !== ALLOWED && GLASS_IMPORT.test(readFileSync(join(ROOT, file), 'utf8')));
    expect(offenders).toEqual([]);
  });
});
