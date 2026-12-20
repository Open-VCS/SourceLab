import type { ElementContent, Root } from 'hast';
import { toHtml } from 'hast-util-to-html';
import { defaultHandlers, toHast } from 'mdast-util-to-hast';
import remarkGfm from 'remark-gfm';
import remarkParse from 'remark-parse';
import { unified } from 'unified';
import { resolveRepositoryMarkdownImage, resolveRepositoryMarkdownLink, type RepositoryMarkdownContext } from './repositories/markdown-links';
import { fragmentText, parseRepositoryHTML, repositoryHeadingId, trustedReadmeBadge } from './repositories/readme-html';

export type RelativeMarkdownLink = (href: string) => string | null;

export type HighlightFence = (source: string, tag: string) => ElementContent[] | undefined;

const markdown = unified().use(remarkParse).use(remarkGfm).freeze();

const safeHref = (raw: string, repository?: RepositoryMarkdownContext, relativeLink?: RelativeMarkdownLink): string | null => {
  const href = raw.trim();
  if (Array.from(href).some((char) => char.charCodeAt(0) < 32 || char.charCodeAt(0) === 127)) return null;
  if (repository && /^#L[0-9]+(?:-L[0-9]+)?$/.test(href)) {
    const file = repository.path.split('/').at(-1);
    if (file) return resolveRepositoryMarkdownLink(`./${encodeURIComponent(file)}${href}`, repository);
  }
  if (/^(https?:\/\/|mailto:|#|\?)/i.test(href)) return href;
  if (href.startsWith('/') && !/^\/[\s/\\]/.test(href)) return href;
  return repository ? resolveRepositoryMarkdownLink(href, repository) : relativeLink?.(href) ?? null;
};

// Prepare either trusted Markdown output or the explicitly allowlisted repository tree.
function prepare(nodes: ElementContent[], noteLabelId: string, imageBudget: { remaining: number }, repository?: RepositoryMarkdownContext, anchors?: { scope: string; headings: Set<string> }, relativeLink?: RelativeMarkdownLink): ElementContent[] {
  return nodes.flatMap((node): ElementContent[] => {
    if (node.type !== 'element') return [node];
    node.children = prepare(node.children, noteLabelId, imageBudget, repository, anchors, relativeLink);
    if (node.properties.id === 'footnote-label') node.properties.id = noteLabelId;
    if (node.tagName === 'a') {
      const href = typeof node.properties.href === 'string' ? safeHref(node.properties.href, repository, relativeLink) : null;
      if (!href) return node.children;
      const hash = href.startsWith('#') ? fragmentText(href.slice(1)) : null;
      node.properties.href = hash && anchors?.headings.has(hash)
        ? `#${repositoryHeadingId(anchors.scope, hash)}` : href;
      if ('dataFootnoteRef' in node.properties) node.properties.ariaDescribedBy = [noteLabelId];
      node.properties.rel = ['nofollow', 'noopener', 'noreferrer'];
    } else if (node.tagName === 'img') {
      const alt = String(node.properties.alt ?? '');
      const raw = node.properties.src;
      const badge = repository?.allowTrustedBadges && typeof raw === 'string' ? trustedReadmeBadge(raw) : null;
      const src = repository && imageBudget.remaining > 0 && typeof raw === 'string'
        ? resolveRepositoryMarkdownImage(raw, repository) ?? badge : null;
      if (!src) return [{ type: 'text', value: alt }];
      imageBudget.remaining--;
      const { width, height } = node.properties;
      node.properties = { src, alt, width, height, loading: 'lazy', decoding: 'async', referrerPolicy: 'no-referrer',
        ...(badge ? { crossOrigin: 'anonymous' } : {}),
      };
    } else if (node.tagName === 'table') {
      const header = node.children.find((child) => child.type === 'element' && child.tagName === 'thead');
      if (header?.type === 'element') {
        for (const row of header.children) {
          if (row.type !== 'element') continue;
          for (const cell of row.children) if (cell.type === 'element' && cell.tagName === 'th') {
            cell.properties.scope = 'col';
          }
        }
      }
      return [{ type: 'element', tagName: 'div', properties: { className: ['table-scroll'] }, children: [node] }];
    }
    return [node];
  });
}

function markdownTree(source: string, scope: string, repository?: RepositoryMarkdownContext, highlightFence?: HighlightFence, relativeLink?: RelativeMarkdownLink): Root {
  let highlightBudget = 96 * 1024;
  const tree = toHast(markdown.parse(source), {
    clobberPrefix: `markdown-${scope}-`,
    allowDangerousHtml: Boolean(repository),
    handlers: {
      // Social content preserves literal HTML. Repository HTML is parsed below
      // and must pass the explicit element/attribute allowlist.
      ...(!repository ? { html: (_state, node) => ({ type: 'text', value: node.value }) } : {}),
      ...(highlightFence ? { code: (state, node) => {
        const pre = defaultHandlers.code(state, node);
        const code = pre.children[0];
        const raw = code?.type === 'element' ? code.children[0] : undefined;
        const tag = node.lang?.split(/\s+/, 1)[0];
        if (code?.type === 'element' && raw?.type === 'text' && tag && raw.value.length <= highlightBudget) {
          highlightBudget -= raw.value.length;
          const children = highlightFence(raw.value, tag);
          if (children) code.children = children;
        }
        return pre;
      } } : {}),
    },
  });
  if (tree.type !== 'root') return { type: 'root', children: [] };
  const imageBudget = { remaining: 16 };
  if (repository || relativeLink) {
    const { nodes, headings } = parseRepositoryHTML(tree, scope);
    tree.children = prepare(nodes, `markdown-${scope}-footnote-label`, imageBudget, repository, { scope, headings }, relativeLink);
  } else {
    tree.children = tree.children.flatMap((node) =>
      node.type === 'doctype' ? [] : prepare([node], `markdown-${scope}-footnote-label`, imageBudget),
    );
  }
  return tree;
}

export function markdownNodes(source: string, scope: string, repository?: RepositoryMarkdownContext, highlightFence?: HighlightFence, relativeLink?: RelativeMarkdownLink): ElementContent[] {
  return markdownTree(source, scope, repository, highlightFence, relativeLink).children.filter(
    (node): node is ElementContent => node.type === 'element' || node.type === 'text',
  );
}

export { markdownNodes as repositoryMarkdownNodes };

export function renderMarkdown(source: string, scope: string, repository?: RepositoryMarkdownContext, highlightFence?: HighlightFence, relativeLink?: RelativeMarkdownLink): string {
  return toHtml(markdownTree(source, scope, repository, highlightFence, relativeLink), { allowDangerousHtml: false });
}
