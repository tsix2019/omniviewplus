import { palettes } from '@/theme/tokens';

import { stackScreenOptions } from '../stackColors';

describe('stackScreenOptions', () => {
  it('colors native headers from the palette', () => {
    expect(stackScreenOptions(palettes.dark)).toEqual({
      headerTintColor: palettes.dark.tint,
      headerTitleStyle: { color: palettes.dark.text },
      headerStyle: { backgroundColor: palettes.dark.background },
      headerShadowVisible: false,
      contentStyle: { backgroundColor: palettes.dark.background },
    });
  });
});
