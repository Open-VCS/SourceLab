import { describe, expect, it } from 'vitest';
import {
  findSourceLines,
  maxVisibleSourceLines,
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

describe('find in source', () => {
  it('matches literal text case-insensitively and counts a line only once', () => {
    expect(findSourceLines(['A.[B] a.[b]', 'axb', 'a.[b]'], 'A.[b]')).toEqual([
      1, 3,
    ]);
  });

  it('ignores blank queries and does not report lines outside the viewer', () => {
    const lines = Array.from(
      { length: maxVisibleSourceLines + 1 },
      () => 'blank',
    );
    lines[maxVisibleSourceLines - 1] = 'needle';
    lines[maxVisibleSourceLines] = 'needle';
    expect(findSourceLines(lines, '  ')).toEqual([]);
    expect(findSourceLines(lines, 'needle')).toEqual([maxVisibleSourceLines]);
  });
});
