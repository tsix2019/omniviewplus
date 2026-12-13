import { existsSync, readFileSync } from 'node:fs';
import { join } from 'node:path';

import en from '@/i18n/en.json';

import { TAB_NAMES } from '../tabs';

const TABS_DIR = join(__dirname, '..', '..', '..', 'app', '(tabs)');

describe('tabs', () => {
  it('fit the Android tab bar', () => {
    expect(TAB_NAMES).toEqual(['overview', 'alerts', 'attention', 'settings']);
    expect(TAB_NAMES.length).toBeLessThanOrEqual(5);
  });

  it('each have a stack and a screen', () => {
    for (const name of TAB_NAMES) {
      expect([name, existsSync(join(TABS_DIR, name, '_layout.tsx'))]).toEqual([name, true]);
      expect([name, existsSync(join(TABS_DIR, name, 'index.tsx'))]).toEqual([name, true]);
    }
  });

  it('each have a trigger with a translated label in the tab layout', () => {
    const layout = readFileSync(join(TABS_DIR, '_layout.tsx'), 'utf8');
    for (const name of TAB_NAMES) {
      expect(layout).toContain(`<NativeTabs.Trigger name="${name}">`);
      expect(layout).toContain(`t('tabs.${name}')`);
      expect((en.tabs as Record<string, string>)[name]).toBeTruthy();
    }
  });
});
