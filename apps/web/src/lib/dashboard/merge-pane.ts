import type { Side } from './conflict-draft';

export type Span = { start: number; count: number };
export type Ranges = ReadonlyArray<Record<Side, Span> | undefined>;
type Block = { hunk: number; top: number; end: number; ghost: boolean; added: boolean };
export type Pane = { lines: readonly string[]; blocks: readonly Block[]; height: number };
export const lineHeight = 22;

/** Insert an explicitly numbered-less row for a zero-line alternative. No display data enters the draft. */
export function paneFor(text: string, ranges: Ranges, side: Side): Pane {
  const lines = text ? text.split('\n') : [];
  if (text.endsWith('\n')) lines.pop();
  // Render physical content without its CRLF delimiter. The byte-preserving
  // conflict alternatives and assembled save result never use these rows.
  for (let i = 0; i < lines.length; i++) {
    if ((i < lines.length - 1 || text.endsWith('\n')) && lines[i]?.endsWith('\r')) {
      lines[i] = lines[i]?.slice(0,-1) ?? '';
    }
  }
  const blocks: Block[] = [];
  let offset = 0;
  let previous = 0;
  for (const [hunk, pair] of ranges.entries()) {
    if (!pair) continue;
    const { start, count } = pair[side];
    if (!Number.isSafeInteger(start) || !Number.isSafeInteger(count) || start < previous || count < 0 || start + count > lines.length) {
      throw new Error('Inconsistent verified conflict coordinates');
    }
    previous = start + count;
    const top = start + offset;
    blocks.push({ hunk, top, end: top + Math.max(1, count), ghost: !count, added: !pair.source.count || !pair.target.count });
    if (!count) offset++;
  }
  return { lines, blocks, height: lines.length + offset };
}

export type VisibleGroup = {
  at: number;
  block?: Block;
  rows: { line: number | null; text: string }[];
};

/** Bounded visible DOM even when a 256 KiB file consists mostly of newlines. */
export function visibleGroups(pane: Pane, scrollTop: number, viewHeight: number): VisibleGroup[] {
  const from = Math.max(0, Math.floor(scrollTop / lineHeight) - 4);
  const to = Math.min(pane.height, Math.ceil((scrollTop + viewHeight) / lineHeight) + 4);
  const groups: VisibleGroup[] = [];
  let blockIndex = 0;
  let ghosts = 0;
  for (let at = from; at < to; at++) {
    let block = pane.blocks[blockIndex];
    while (block && block.end <= at) {
      if (block.ghost) ghosts++;
      block = pane.blocks[++blockIndex];
    }
    const active = block && block.top <= at ? block : undefined;
    const row = at - ghosts;
    let group = groups.at(-1);
    if (!group || group.block !== active) {
      group = { at, block: active, rows: [] };
      groups.push(group);
    }
    group.rows.push({ line: active?.ghost ? null : row, text: active?.ghost ? '' : pane.lines[row] ?? '' });
  }
  return groups;
}

/** Link scroll between verified landmarks, never use interpolated positions as change coordinates. */
export function linkedLine(from: Pane, to: Pane, line: number): number {
  let a = 0, b = 0;
  const project = (endA: number, endB: number) => endA > a ? b + (line - a) / (endA - a) * (endB - b) : b;
  for (let i = 0; i < from.blocks.length; i++) {
    const lhs = from.blocks[i], rhs = to.blocks[i];
    if (!lhs || !rhs) continue;
    if (line < lhs.top) return project(lhs.top, rhs.top);
    a = lhs.top; b = rhs.top;
    if (line < lhs.end) return project(lhs.end, rhs.end);
    a = lhs.end; b = rhs.end;
  }
  return project(from.height, to.height);
}

export function ribbonPath(a: number, b: number, c: number, d: number): string {
  return `M0 ${a} C32 ${a} 28 ${c} 60 ${c} L60 ${d} C28 ${d} 32 ${b} 0 ${b} Z`;
}
