import type { CompareFile } from '$lib/api/lore';

export const MAX_RENDERED_DIFF_LINES = 4000;
export type ReviewSide = 'base' | 'head';
export type PatchLine = {
  kind: 'add' | 'delete' | 'hunk' | 'meta' | 'context';
  text: string;
  base?: number;
  head?: number;
  hunk?: number;
};

export function reviewPatchLines(file: CompareFile, limit = MAX_RENDERED_DIFF_LINES): { lines: PatchLine[]; total: number } {
  const input = file.patch.split('\n');
  if (input.at(-1) === '') input.pop();
  const lines: PatchLine[] = [];
  let hunk = -1;
  let base = 0;
  let head = 0;
  let baseEnd = 0;
  let headEnd = 0;
  for (const line of input.slice(0, limit)) {
    if (line.startsWith('@@ ')) {
      hunk++;
      const coords = file.review_hunks?.[hunk];
      base = coords?.base_start ?? 0;
      head = coords?.head_start ?? 0;
      baseEnd = base + (coords?.base_count ?? 0);
      headEnd = head + (coords?.head_count ?? 0);
      lines.push({ kind: 'hunk', text: line });
    } else if (line.startsWith('\\') || (hunk < 0 && (line.startsWith('+++') || line.startsWith('---')))) {
      lines.push({ kind: 'meta', text: line });
    } else if (line.startsWith('+')) {
      lines.push({ kind: 'add', text: line.slice(1), head: head > 0 && head < headEnd ? head++ : undefined, hunk });
    } else if (line.startsWith('-')) {
      lines.push({ kind: 'delete', text: line.slice(1), base: base > 0 && base < baseEnd ? base++ : undefined, hunk });
    } else if (line.startsWith(' ')) {
      lines.push({ kind: 'context', text: line.slice(1), base: base > 0 && base < baseEnd ? base++ : undefined, head: head > 0 && head < headEnd ? head++ : undefined, hunk });
    } else {
      lines.push({ kind: 'context', text: line });
    }
  }
  return { lines, total: input.length };
}

export type SplitReviewRow =
  | { readonly kind: 'shared'; readonly line: PatchLine }
  | { readonly kind: 'paired'; readonly base?: PatchLine; readonly head?: PatchLine };

/** Pair removals and additions by position within a contiguous change block.
 * This is visual alignment only; the original pinned coordinates never change. */
export function splitReviewRows(lines: readonly PatchLine[]): SplitReviewRow[] {
  const rows: SplitReviewRow[] = [];
  let before: PatchLine[] = [];
  let after: PatchLine[] = [];
  const flush = () => {
    for (let index = 0; index < Math.max(before.length, after.length); index++) {
      rows.push({ kind: 'paired', base: before[index], head: after[index] });
    }
    before = [];
    after = [];
  };
  for (const line of lines) {
    if (line.kind === 'delete') before.push(line);
    else if (line.kind === 'add') after.push(line);
    else {
      flush();
      if (line.kind === 'context') rows.push({ kind: 'paired', base: line, head: line });
      else rows.push({ kind: 'shared', line });
    }
  }
  flush();
  return rows;
}

export const reviewFileId = (path: string) => `review-file-${encodeURIComponent(path)}`;
export const reviewFileHref = (path: string) => `#${encodeURIComponent(reviewFileId(path))}`;

export type SplitReviewSection = {
  rows: SplitReviewRow[];
  change: number;
  removed: number;
  added: number;
};

/** Group the same aligned review rows into display-only change ranges. A
 * metadata or context line always separates ranges, even at a hunk boundary. */
export function splitReviewSections(lines: readonly PatchLine[]): SplitReviewSection[] {
  const sections: SplitReviewSection[] = [];
  let change = 0;
  for (const row of splitReviewRows(lines)) {
    const removed = row.kind === 'paired' && row.base?.kind === 'delete' ? 1 : 0;
    const added = row.kind === 'paired' && row.head?.kind === 'add' ? 1 : 0;
    const changed = Boolean(removed || added);
    let section = sections.at(-1);
    if (!section || Boolean(section.change) !== changed) {
      section = { rows: [], change: changed ? ++change : 0, removed: 0, added: 0 };
      sections.push(section);
    }
    section.rows.push(row);
    section.removed += removed;
    section.added += added;
  }
  return sections;
}
