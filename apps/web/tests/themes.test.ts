import { describe, expect, it } from 'vitest';
import { themeSchema } from '../src/lib/api/themes';
import { builtins, sourceLab, themeStyle } from '../src/lib/themes';

describe('theme interchange', () => {
  it('round trips every preset as an independent custom theme', () => {
    for (const theme of builtins) {
      const imported = themeSchema.parse({ ...theme, id: 'custom-copy' });
      expect(themeStyle(imported)).toBe(themeStyle(theme));
      expect(imported.dark).not.toBe(theme.dark);
    }
  });
  it('rejects executable values, out-of-range dimensions and built-in IDs', () => {
    const copy = { ...sourceLab, id: 'custom-copy' };
    for (const invalid of [
      sourceLab,
      { ...copy, css: 'body{}' },
      { ...copy, font: 'url(foo)' },
      { ...copy, border: 1000 },
      { ...copy, light: { ...copy.light, accent: '#fff;display:none' } },
    ]) {
      expect(themeSchema.safeParse(invalid).success).toBe(false);
    }
  });
});
