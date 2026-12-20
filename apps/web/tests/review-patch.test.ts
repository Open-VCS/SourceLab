import { describe, expect, it } from 'vitest';
import type { CompareFile } from '../src/lib/api/lore';
import { reviewFileHref, reviewFileId, reviewPatchLines, splitReviewRows, splitReviewSections } from '../src/lib/repositories/review-patch';

describe('split review rows', () => {
  const file: CompareFile = {
    path: 'src/scene/renderer.cpp', action: 'keep', binary: false, additions: 3, deletions: 2,
    patch: '--- file@1\n+++ file@2\n@@ -2,3 +7,4 @@\n context\n--looks-like-header\n-two\n+++starts-with-pluses\n+second\n+third\n@@ -10 +20 @@\n same\n',
    review_hunks: [{ base_start: 2, base_count: 3, head_start: 7, head_count: 4 }, { base_start: 10, base_count: 1, head_start: 20, head_count: 1 }],
  };

  it('pairs replacements without renumbering, swallowing marker-shaped code, or crossing hunks', () => {
    const rows = splitReviewRows(reviewPatchLines(file).lines);
    const pairs = rows.flatMap((row) => row.kind === 'paired' ? [[row.base?.base, row.head?.head]] : []);
    expect(pairs).toEqual([[2, 7], [3, 8], [4, 9], [undefined, 10], [10, 20]]);
    expect(rows[4]).toMatchObject({
      kind: 'paired', base: { text: '-looks-like-header', base: 3 }, head: { text: '++starts-with-pluses', head: 8 },
    });
  });

  it('keeps the original rendering limit and does not create lines beyond it', () => {
    const patch = reviewPatchLines(file, 5);
    expect(patch.lines).toHaveLength(5);
    expect(patch.total).toBeGreaterThan(5);
    expect(splitReviewRows(patch.lines).at(-1)).toMatchObject({ kind: 'paired', base: { base: 3 } });
  });

  it('groups consecutive changes without absorbing context, metadata, or the next deletion', () => {
    const patch = reviewPatchLines({ ...file, patch: '@@ -1,4 +1,4 @@\n-removed\n+added\n+more\n same\n-only old\n\\ No newline at end of file\n@@ -8,0 +8,1 @@\n+only new\n' });
    const sections = splitReviewSections(patch.lines);
    expect(sections.filter((s) => s.change).map(({ change, removed, added }) => [change, removed, added]))
      .toEqual([[1, 1, 2], [2, 1, 0], [3, 0, 1]]);
    expect(sections.flatMap((section) => section.rows)).toEqual(splitReviewRows(patch.lines));
  });

  it('creates distinct links and DOM ids for punctuation and percent-encoded paths', () => {
    const path = 'Code/with spaces & #symbols %.cpp';
    expect(decodeURIComponent(reviewFileHref(path).slice(1))).toBe(reviewFileId(path));
    expect(reviewFileId('part/sub.cpp')).not.toBe(reviewFileId('part%2Fsub.cpp'));
  });
});
