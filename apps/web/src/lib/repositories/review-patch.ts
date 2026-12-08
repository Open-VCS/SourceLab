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
