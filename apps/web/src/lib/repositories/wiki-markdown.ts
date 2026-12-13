import { resolveRelativeMarkdownPath } from './markdown-links';

// Match the web wiki's literal Markdown path contract. Never turn a
// non-page attachment into a link to the parent repository's file browser.
export function wikiMarkdownLink(href: string, documentPath: string, wikiHref: (page: string) => string): string | null {
  const target = resolveRelativeMarkdownPath(href, documentPath);
  if (!target || target.directory || target.path.length > 240 || !target.path.endsWith('.md') ||
    !target.segments.every((segment) => /^[A-Za-z0-9][A-Za-z0-9 _.-]{0,95}$/.test(segment) && !/[ .]$/.test(segment))) return null;
  return wikiHref(target.path) + target.hash;
}
