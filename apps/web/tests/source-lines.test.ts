import { describe, expect, it } from 'vitest';
import {
  parseSourceLine,
  restoreSourceRange,
} from '$lib/repositories/source-lines';

describe('source line navigation', () => {
  it.each(['', '0', '-2', '1.2', '1e2', '6', '999999999999999999999'])(
    'rejects an invalid or nonvisible line: %s',
    (value) => {
      expect(parseSourceLine(value, 5)).toBeNull();
    },
  );

  it('accepts visible lines and permits surrounding whitespace', () => {
    expect(parseSourceLine(' 5 ', 5)).toBe(5);
  });

  it('supports legacy query links and fragment-only links', () => {
    expect(
      restoreSourceRange(new URLSearchParams('line=1&end=2'), '#L4', 5),
    ).toEqual({ start: 1, end: 2 });
    expect(restoreSourceRange(new URLSearchParams(), '#L3-L5', 5)).toEqual({
      start: 3,
      end: 5,
    });
  });

  it('ignores inverted and out-of-range links', () => {
    expect(restoreSourceRange(new URLSearchParams(), '#L3-L2', 5)).toBeNull();
    expect(
      restoreSourceRange(new URLSearchParams('line=1&end=6'), '', 5),
    ).toBeNull();
  });
});
