import { resolveRelativeMarkdownPath } from './markdown-links';

// Non-page wiki links are downloads from the companion repository, not
// links into the parent Code view. Keep paths literal for native Lore.
export function wikiAttachmentLink(
  href: string,
  documentPath: string,
  attachmentHref: (file: string) => string,
): string | null {
  const target = resolveRelativeMarkdownPath(href, documentPath);
  if (!target || target.directory || target.path.length > 240 ||
    !target.segments.every((segment) => /^[A-Za-z0-9][A-Za-z0-9 _.-]{0,95}$/.test(segment) && !/[ .]$/.test(segment)) ||
    /\.md$/i.test(target.path) || target.hash || target.query.size) return null;
  return attachmentHref(target.path);
}
