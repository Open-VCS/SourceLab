import { describe, expect, it } from 'vitest';
import { formatBinaryBytes } from '$lib/format-bytes';

describe('formatBinaryBytes', () => {
  const compact = new Intl.NumberFormat('en-GB', { maximumFractionDigits: 1 });

  it.each([
    [0, '0 B'],
    [1023, '1,023 B'],
    [1024, '1 KiB'],
    [1536, '1.5 KiB'],
    [1024 ** 2, '1 MiB'],
    [1024 ** 3, '1 GiB'],
    [1024 ** 4, '1 TiB'],
    [1024 ** 5, '1 PiB'],
    [2 ** 53 - 1, '8 PiB'],
  ])('formats %d bytes as %s', (bytes, display) => {
    expect(formatBinaryBytes(bytes, compact)).toBe(display);
  });

  it('retains usage precision and the number formatter locale', () => {
    const detailed = new Intl.NumberFormat('de-DE', { maximumFractionDigits: 2 });
    expect(formatBinaryBytes(1383, compact)).toBe('1.4 KiB');
    expect(formatBinaryBytes(1383, detailed)).toBe('1,35 KiB');
  });
});
