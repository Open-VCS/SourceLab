import type { ElementContent } from 'hast';

export type MarkdownEmbed =
  | { provider: 'youtube'; kind: 'video'; id: string }
  | { provider: 'figma'; kind: 'design' | 'board' | 'proto'; id: string };
const youtubeHosts = new Set(['www.youtube.com', 'youtube.com', 'm.youtube.com', 'youtu.be']);
const figmaHosts = new Set(['www.figma.com', 'figma.com']);
const youtubeId = /^[a-zA-Z0-9_-]{11}$/;

export function mayContainMarkdownEmbed(source: string): boolean {
  return /youtube\.com|youtu\.be|figma\.com/i.test(source);
}

/** Never transfer the authored URL, credentials, or query to the provider.
 * We admit a media identifier and rebuild its local, policy-gated request. */
export function parseMarkdownEmbed(href: string): MarkdownEmbed | undefined {
  if (href.length > 2048 || !/^https:\/\/[a-z0-9.-]+(?=[/?#]|$)/i.test(href) || /[\\\s]/.test(href)) return;
  if (Array.from(href).some((char) => char.charCodeAt(0) < 32 || char.charCodeAt(0) === 127)) return;
  let url: URL;
  try {
    url = new URL(href);
  } catch {
    return;
  }
  if (url.protocol !== 'https:' || url.username || url.password || url.port) return;
  if (figmaHosts.has(url.hostname)) {
    const [, kind, key] = url.pathname.split('/');
    if ((kind === 'design' || kind === 'board' || kind === 'proto') && key && /^[a-zA-Z0-9]{10,64}$/.test(key)) {
      return { provider: 'figma', kind, id: key };
    }
    return;
  }
  if (!youtubeHosts.has(url.hostname)) return;
  let id: string | undefined;
  if (url.hostname === 'youtu.be') {
    id = /^\/([a-zA-Z0-9_-]{11})\/?$/.exec(url.pathname)?.[1];
  } else if (url.pathname === '/watch') {
    const ids = url.searchParams.getAll('v');
    if (ids.length === 1) id = ids[0];
  } else {
    id = /^\/(?:embed|shorts|live)\/([a-zA-Z0-9_-]{11})\/?$/.exec(url.pathname)?.[1];
  }
  return id && youtubeId.test(id) ? { provider: 'youtube', kind: 'video', id } : undefined;
}

export function standaloneMarkdownEmbed(node: ElementContent): MarkdownEmbed | undefined {
  if (node.type !== 'element' || node.tagName !== 'p' || node.children.length !== 1) return;
  const link = node.children[0];
  if (link?.type !== 'element' || link.tagName !== 'a' || typeof link.properties.href !== 'string') return;
  return parseMarkdownEmbed(link.properties.href);
}

export const markdownEmbedPath = ({ provider, kind, id }: MarkdownEmbed): string =>
  `/api/v1/markdown-embeds/${provider}/${kind}/${id}`;
