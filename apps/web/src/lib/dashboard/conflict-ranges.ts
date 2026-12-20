import type { ConflictPreview, MergeSegment } from '$lib/api/pull-conflicts';

type Hunk = Extract<MergeSegment, { kind: 'conflict' }>;
type LineRange = { start: number; count: number };
export type ConflictRange = { source: LineRange; target: LineRange };

// The server already bounds a pinned file to 256 KiB and a preview to 512 hunks.
// Never spend unbounded work trying to decorate an incompatible preview.
const maxSideLength = 256 * 1024;
const maxHunks = 512;

// Retain terminators for exact matching (including CRLF and unterminated EOF).
// A final LF does not create an additional physical line.
function lines(text: string): string[] {
  const out: string[] = [];
  for (let at = 0; at < text.length;) {
    const lf = text.indexOf('\n', at);
    const end = lf === -1 ? text.length : lf + 1;
    out.push(text.slice(at, end));
    at = end;
  }
  return out;
}

// KMP over physical lines. Across all hunks each directional pass advances
// through its parent only once, even with long overlapping runs of equal lines.
function find(lines: string[], pattern: string[], from: number): number {
  if (!pattern.length) return from;
  const prefix = new Uint32Array(pattern.length);
  for (let i = 1, j = 0; i < pattern.length; i++) {
    while (j && pattern[i] !== pattern[j]) j = prefix[j - 1] ?? 0;
    if (pattern[i] === pattern[j]) j++;
    prefix[i] = j;
  }
  for (let i = from, j = 0; i < lines.length; i++) {
    while (j && lines[i] !== pattern[j]) j = prefix[j - 1] ?? 0;
    if (lines[i] === pattern[j]) j++;
    if (j === pattern.length) return i - j + 1;
  }
  return -1;
}

function earliest(parent: string[], alternatives: string[][]): number[] | undefined {
  const starts: number[] = [];
  let cursor = 0;
  for (const alternative of alternatives) {
    const start = find(parent, alternative, cursor);
    if (start < 0) return undefined;
    starts.push(start);
    cursor = start + alternative.length;
  }
  return starts;
}

function place(text: string, hunks: Hunk[], side: keyof ConflictRange): (LineRange | undefined)[] | undefined {
  if (text.length > maxSideLength || hunks.reduce((n, h) => n + h[side].length, 0) > text.length) return undefined;
  const parent = lines(text);
  const parts = hunks.map(h => lines(h[side]));
  const first = earliest(parent, parts);
  if (!first) return undefined;
  const fromEnd = earliest(parent.reverse(), [...parts].reverse().map(part => part.reverse()));
  if (!fromEnd) return undefined;
  return parts.map((part, i) => {
    const start = first[i];
    const reverseStart = fromEnd[parts.length - 1 - i];
    return start !== undefined && reverseStart !== undefined && start === parent.length - reverseStart - part.length
      ? { start, count: part.length } : undefined;
  });
}

// Lore's diff3 stream specifies the alternatives and their order, NOT parent
// offsets. Clean portions of its merged result can differ from *both* parents.
// Every real placement embeds all alternatives in order without overlap. Greedy
// forward/backward embeddings bound every such placement; only equal bounds
// prove a coordinate. A zero-line alternative is permitted at a boundary, but
// never guessed from a nearby match. This affects presentation, never saving.
export function conflictRanges(file: ConflictPreview['files'][number]): (ConflictRange | undefined)[] {
  const hunks = (file.segments ?? []).filter((seg): seg is Hunk => seg.kind === 'conflict');
  if (!hunks.length || hunks.length > maxHunks) return hunks.map(() => undefined);
  const source = place(file.source, hunks, 'source');
  const target = place(file.target, hunks, 'target');
  return hunks.map((_, i) => {
    const s = source?.[i], t = target?.[i];
    return s && t ? { source: s, target: t } : undefined;
  });
}
