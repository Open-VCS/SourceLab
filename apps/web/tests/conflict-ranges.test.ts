import { describe, expect, test } from 'vitest';
import type { MergeSegment } from '../src/lib/api/pull-conflicts';
import { conflictRanges } from '../src/lib/dashboard/conflict-ranges';

const conflict = (source: string, target: string): MergeSegment => ({ kind: 'conflict', source, target });
const clean = (text: string): MergeSegment => ({ kind: 'clean', text });
const locate = (source: string, target: string, ...segments: MergeSegment[]) =>
  conflictRanges({ path: 'conflict.go', source, target, segments });
const r = (s: number, t: number, count = 1) =>
  ({ source: { start: s, count }, target: { start: t, count } });

describe('pinned parent range evidence', () => {
  test('merged clean text is not a parent offset', () => {
    expect(locate('S\nS\nleft\nafter\n', 'right\nT\nafter\n',
      clean('S\nS\n'), conflict('left\n', 'right\n'), clean('T\nafter\n')))
      .toEqual([r(2, 0)]);
  });

  test('preserves LF, CRLF, authoritative EOF bytes, different side lengths and empty lines', () => {
    expect(locate('x\nx\r\n\r\nlast', 't\r\nlater\n\nlast\n',
      conflict('x\r\n\r\n', 't\r\n'), conflict('last', '\nlast\n')))
      .toEqual([{ source: { start: 1, count: 2 }, target: { start: 0, count: 1 } },
        { source: { start: 3, count: 1 }, target: { start: 2, count: 2 } }]);
    expect(locate('one\r\n', 'other\n', conflict('one', 'other\n'))).toEqual([undefined]);
    expect(locate('not-a-match\n', 'other\n', conflict('match\n', 'other\n'))).toEqual([undefined]);
  });

  test('requires complete viable ordered embeddings on both sides; never picks the first duplicate', () => {
    expect(locate('a\nb\na\n', '1\n2\n', conflict('a\n', '1\n'), conflict('b\n', '2\n')))
      .toEqual([r(0, 0), r(1, 1)]);
    expect(locate('a\na\nb\n', '1\n2\n', conflict('a\n', '1\n'), conflict('b\n', '2\n')))
      .toEqual([undefined, r(2, 1)]);
    expect(locate('b\na\n', '1\n2\n', conflict('a\n', '1\n'), conflict('b\n', '2\n')))
      .toEqual([undefined, undefined]);
    expect(locate('a\na\na\n', '1\n2\n', conflict('a\na\n', '1\n'), conflict('a\na\n', '2\n')))
      .toEqual([undefined, undefined]);
  });

  test('empty alternative denotes a boundary, not an extra physical line', () => {
    expect(locate('', 'x', conflict('', 'x'))).toEqual([{ source: { start: 0, count: 0 }, target: { start: 0, count: 1 } }]);
    expect(locate('s\n', 't\nnew', conflict('s\n', 't\n'), conflict('', 'new')))
      .toEqual([r(0, 0), { source: { start: 1, count: 0 }, target: { start: 1, count: 1 } }]);
    expect(locate('s\n', 't\nnew', clean('s\n'), conflict('', 'new'))).toEqual([undefined]);
  });

  test('absent native hunks do not synthesize positions; out-of-bound input degrades safely', () => {
    expect(conflictRanges({path:'a',source:'a',target:'b'})).toEqual([]);
    expect(locate('s'.repeat(256 * 1024 + 1), 't', conflict('s', 't'))).toEqual([undefined]);
    const tooMany = Array.from({length:513}, () => conflict('', 't\n'));
    expect(locate('', 't\n'.repeat(513), ...tooMany)).toEqual(Array(513).fill(undefined));
  });

  test('bounded repeat-heavy files preserve unique end ranges', () => {
    const repeated = 'a\n'.repeat(100_000);
    expect(locate(repeated + 'b\n', repeated + 'c\n', conflict('a\n'.repeat(256) + 'b\n', 'c\n')))
      .toEqual([{source:{start:100_000 - 256,count:257},target:{start:100_000,count:1}}]);
  });

  test('matches a brute-force oracle over all small ordered placements (including overlap and empty sides)', () => {
    const blocks = ['', 'a', 'b', 'aa', 'ab', 'ba', 'bb'];
    const asLines = (s: string) => Array.from(s, c => c + '\n').join('');
    for (const parent of ['', 'a', 'b', 'aba', 'aaaa', 'abab', 'abba', 'baaa']) {
      for (const a of blocks) for (const b of blocks) for (const c of blocks) {
        const patterns = [a, b, c], placements: number[][] = [];
        function enumerate(i: number, next: number, starts: number[]) {
          const p = patterns[i];
          if (p === undefined) { placements.push(starts); return; }
          for (let j = next; j + p.length <= parent.length; j++) {
            if (parent.startsWith(p, j)) enumerate(i + 1, j + p.length, [...starts, j]);
          }
        }
        enumerate(0, 0, []);
        const actual = locate(asLines(parent), '0\n1\n2\n', ...patterns.map((p,i) => conflict(asLines(p), i + '\n')));
        const expected = patterns.map((p,i) => {
          const starts = new Set(placements.map(s => s[i]));
          return starts.size === 1 ? { source:{start:[...starts][0],count:p.length},target:{start:i,count:1} } : undefined;
        });
        expect(actual, JSON.stringify({parent, patterns})).toEqual(expected);
      }
    }
  });
});
