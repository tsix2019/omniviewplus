import { stripHidden } from '../text';

describe('stripHidden', () => {
  it('removes control and format characters and trims', () => {
    expect(stripHidden(' a\u0000b\u0085c\u061cd\u200be\u202ef\u2066g\u2069h\ufeffi\u00ad ')).toBe('abcdefghi');
  });

  it('keeps ordinary text, including other scripts and emoji', () => {
    expect(stripHidden('NAS 东区 – Ünïcode 🙂')).toBe('NAS 东区 – Ünïcode 🙂');
  });

  it('can leave nothing', () => {
    expect(stripHidden('\u200b\u200e\u0007')).toBe('');
  });
});
