export const maxVisibleSourceLines = 20_000;

export type SourceLineRange = { start: number; end: number };

export const parseSourceLine = (
  value: string | null,
  maximum: number,
): number | null => {
  const text = value?.trim() ?? '';
  if (!/^[0-9]+$/.test(text)) return null;
  const line = Number(text);
  return Number.isSafeInteger(line) && line >= 1 && line <= maximum
    ? line
    : null;
};

export const restoreSourceRange = (
  search: URLSearchParams,
  hash: string,
  maximum: number,
): SourceLineRange | null => {
  const fragment = /^#L([0-9]+)(?:-L([0-9]+))?$/.exec(hash);
  const startValue = search.get('line') ?? fragment?.[1] ?? null;
  const endValue = search.has('line')
    ? search.get('end')
    : (fragment?.[2] ?? null);
  const start = parseSourceLine(startValue, maximum);
  const end = endValue === null ? start : parseSourceLine(endValue, maximum);
  return start === null || end === null || end < start ? null : { start, end };
};

export const findSourceLines = (
  lines: readonly string[],
  query: string,
): readonly number[] => {
  if (!query.trim()) return [];
  const needle = query.toLowerCase();
  const matches: number[] = [];
  for (
    let index = 0;
    index < Math.min(lines.length, maxVisibleSourceLines);
    index += 1
  ) {
    if (lines[index]?.toLowerCase().includes(needle)) matches.push(index + 1);
  }
  return matches;
};
