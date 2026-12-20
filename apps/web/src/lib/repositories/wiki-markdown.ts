import { resolveRelativeMarkdownPath } from './markdown-links';

// Match the web wiki's literal Markdown path contract.
export function validWikiPagePath(path: string): boolean {
  return path.length <= 240 && path.endsWith('.md') &&
    path.split('/').every((segment) => /^[A-Za-z0-9][A-Za-z0-9 _.-]{0,95}$/.test(segment) && !/[ .]$/.test(segment));
}

// Never turn an attachment into a link to the parent repository's file browser.
export function wikiMarkdownLink(href: string, documentPath: string, wikiHref: (page: string) => string): string | null {
  const target = resolveRelativeMarkdownPath(href, documentPath);
  if (!target || target.directory || !validWikiPagePath(target.path)) return null;
  return wikiHref(target.path) + target.hash;
}
