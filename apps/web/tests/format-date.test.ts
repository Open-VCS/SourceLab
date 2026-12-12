import { describe, expect, it } from 'vitest';

import { formatDateTime } from '../src/lib/format-date';

describe('formatDateTime', () => {
  it('preserves locale date and time presentation for each input form', () => {
    const date = new Date('2026-07-24T12:34:56Z');
    const expected = date.toLocaleString();

    expect(formatDateTime(date)).toBe(expected);
    expect(formatDateTime(date.toISOString())).toBe(expected);
    expect(formatDateTime(date.getTime())).toBe(expected);
  });
});
