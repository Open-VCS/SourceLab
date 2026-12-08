import { resolveRepositoryMarkdownLink, type RepositoryMarkdownContext } from './repositories/markdown-links';

export type InlinePart =
  | { readonly kind: 'text'; readonly value: string }
  | { readonly kind: 'code' | 'strong' | 'emphasis' | 'strike'; readonly value: string }
  | { readonly kind: 'link'; readonly label: string; readonly href: string };

export type MarkdownBlock =
  | { readonly kind: 'heading'; readonly level: number; readonly parts: readonly InlinePart[] }
  | { readonly kind: 'paragraph'; readonly parts: readonly InlinePart[] }
  | { readonly kind: 'code'; readonly language: string; readonly value: string }
  | { readonly kind: 'quote'; readonly parts: readonly InlinePart[] }
  | { readonly kind: 'list'; readonly ordered: boolean; readonly items: readonly (readonly InlinePart[])[] }
  | { readonly kind: 'table'; readonly headings: readonly (readonly InlinePart[])[]; readonly rows: readonly (readonly (readonly InlinePart[])[])[] }
  | { readonly kind: 'rule' };

const safeHref = (raw: string, repository?: RepositoryMarkdownContext): string | null => {
  const href = raw.trim();
  if (repository && /^#L[0-9]+(?:-L[0-9]+)?$/.test(href)) {
    const file = repository.path.split('/').at(-1);
    if (file) return resolveRepositoryMarkdownLink(`./${encodeURIComponent(file)}${href}`, repository);
  }
  if (/^(https?:\/\/|mailto:|#|\?)/i.test(href)) return href;
  if (href.startsWith('/') && !/^\/[\s/\\]/.test(href)) return href;
  return repository ? resolveRepositoryMarkdownLink(href, repository) : null;
};

export const parseInline = (source: string, repository?: RepositoryMarkdownContext): readonly InlinePart[] => {
  const parts: InlinePart[] = [];
  const pattern = /(`([^`]+)`|\*\*([^*]+)\*\*|\*([^*]+)\*|\[([^\]]+)\]\(([^)]+)\)|~~([^~]+)~~)/g;
  let cursor = 0;
  for (const match of source.matchAll(pattern)) {
    const index = match.index ?? 0;
    if (index > cursor) parts.push({ kind: 'text', value: source.slice(cursor, index) });
    if (match[2]) parts.push({ kind: 'code', value: match[2] });
    else if (match[3]) parts.push({ kind: 'strong', value: match[3] });
    else if (match[4]) parts.push({ kind: 'emphasis', value: match[4] });
    else if (match[7]) parts.push({ kind: 'strike', value: match[7] });
    else {
      const href = safeHref(match[6] ?? '', repository);
      if (href) parts.push({ kind: 'link', label: match[5] ?? '', href });
      else parts.push({ kind: 'text', value: match[0] });
    }
    cursor = index + match[0].length;
  }
  if (cursor < source.length) parts.push({ kind: 'text', value: source.slice(cursor) });
  return parts;
};

const tableCells = (line: string): string[] => {
  const input = line.trim().replace(/^\|/, '').replace(/(?<!\\)\|$/, '');
  return input.split(/(?<!\\)\|/).map((cell) => cell.trim().replaceAll('\\|', '|'));
};

export const renderMarkdown = (source: string, repository?: RepositoryMarkdownContext): readonly MarkdownBlock[] => {
  const inline = (value: string) => parseInline(value, repository);
  const lines = source.replace(/\r\n?/g, '\n').split('\n');
  const blocks: MarkdownBlock[] = [];
  let paragraph: string[] = [];
  let code: string[] | null = null;
  let language = '';
  const flush = (): void => {
    if (paragraph.length) blocks.push({ kind: 'paragraph', parts: inline(paragraph.join(' ')) });
    paragraph = [];
  };
  for (let index = 0; index < lines.length; index++) {
    const line = lines[index] ?? '';
    const fence = line.match(/^```\s*([\w+-]*)\s*$/);
    if (fence) {
      flush();
      if (code === null) { code = []; language = fence[1] ?? ''; }
      else { blocks.push({ kind: 'code', language, value: code.join('\n') }); code = null; }
      continue;
    }
    if (code !== null) { code.push(line); continue; }
    if (!line.trim()) { flush(); continue; }
    const heading = line.match(/^(#{1,6})\s+(.+)$/);
    if (heading) { flush(); blocks.push({ kind: 'heading', level: (heading[1] ?? '').length, parts: inline(heading[2] ?? '') }); continue; }
    if (/^\s*(---+|\*\*\*+)\s*$/.test(line)) { flush(); blocks.push({ kind: 'rule' }); continue; }
    const quote = line.match(/^>\s?(.*)$/);
    if (quote) { flush(); blocks.push({ kind: 'quote', parts: inline(quote[1] ?? '') }); continue; }
    if (line.includes('|')) {
      const headingCells = tableCells(line);
      const separatorCells = tableCells(lines[index + 1] ?? '');
      if (headingCells.length <= 64 && headingCells.length === separatorCells.length && separatorCells.every((cell) => /^:?-{3,}:?$/.test(cell))) {
        flush();
        const rows: (readonly InlinePart[])[][] = [];
        index++;
        while (rows.length < 500 && (lines[index + 1] ?? '').includes('|') && !/^\s*[`#>]/.test(lines[index + 1] ?? '')) {
          const cells = tableCells(lines[++index] ?? '');
          rows.push(headingCells.map((_, column) => inline(cells[column] ?? '')));
        }
        blocks.push({ kind: 'table', headings: headingCells.map(inline), rows });
        continue;
      }
    }
    const item = line.match(/^\s*(?:([-+*])|(\d+)\.)\s+(.+)$/);
    if (item) {
      flush();
      const ordered = Boolean(item[2]);
      const itemParts = inline(item[3] ?? '');
      const previous = blocks.at(-1);
      if (previous?.kind === 'list' && previous.ordered === ordered) {
        blocks[blocks.length - 1] = { ...previous, items: [...previous.items, itemParts] };
      } else blocks.push({ kind: 'list', ordered, items: [itemParts] });
      continue;
    }
    paragraph.push(line.trim());
  }
  if (code !== null) blocks.push({ kind: 'code', language, value: code.join('\n') });
  flush();
  return blocks;
};
