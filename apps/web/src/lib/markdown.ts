import type { ElementContent } from 'hast';
import { toHtml } from 'hast-util-to-html';
import { defaultHandlers, toHast } from 'mdast-util-to-hast';
import remarkGfm from 'remark-gfm';
import remarkParse from 'remark-parse';
import { unified } from 'unified';
import { resolveRepositoryMarkdownImage, resolveRepositoryMarkdownLink, type RepositoryMarkdownContext } from './repositories/markdown-links';

export type HighlightFence = (source: string, tag: string) => ElementContent[] | undefined;

const markdown = unified().use(remarkParse).use(remarkGfm).freeze();

const safeHref = (raw: string, repository?: RepositoryMarkdownContext): string | null => {
  const href = raw.trim();
  if (Array.from(href).some((char) => char.charCodeAt(0) < 32 || char.charCodeAt(0) === 127)) return null;
  if (repository && /^#L[0-9]+(?:-L[0-9]+)?$/.test(href)) {
    const file = repository.path.split('/').at(-1);
    if (file) return resolveRepositoryMarkdownLink(`./${encodeURIComponent(file)}${href}`, repository);
  }
  if (/^(https?:\/\/|mailto:|#|\?)/i.test(href)) return href;
  if (href.startsWith('/') && !/^\/[\s/\\]/.test(href)) return href;
  return repository ? resolveRepositoryMarkdownLink(href, repository) : null;
};

// Rewrite only the element tree produced by the Markdown library. Author HTML
// is never parsed as a node tree, and serialization does not allow raw nodes.
function prepare(nodes: ElementContent[], noteLabelId: string, imageBudget: { remaining: number }, repository?: RepositoryMarkdownContext): ElementContent[] {
  return nodes.flatMap((node): ElementContent[] => {
    if (node.type !== 'element') return [node];
    node.children = prepare(node.children, noteLabelId, imageBudget, repository);
    if (node.properties.id === 'footnote-label') node.properties.id = noteLabelId;
    if (node.tagName === 'a') {
      const href = typeof node.properties.href === 'string' ? safeHref(node.properties.href, repository) : null;
      if (!href) return node.children;
      node.properties.href = href;
      if ('dataFootnoteRef' in node.properties) node.properties.ariaDescribedBy = [noteLabelId];
      node.properties.rel = ['nofollow', 'noopener', 'noreferrer'];
    } else if (node.tagName === 'img') {
      const alt = String(node.properties.alt ?? '');
      const raw = node.properties.src;
      const src = repository && imageBudget.remaining > 0 && typeof raw === 'string'
        ? resolveRepositoryMarkdownImage(raw, repository) : null;
      if (!src) return [{ type: 'text', value: alt }];
      imageBudget.remaining--;
      node.properties = { src, alt, loading: 'lazy', decoding: 'async', referrerPolicy: 'no-referrer' };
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

export function renderMarkdown(source: string, scope: string, repository?: RepositoryMarkdownContext, highlightFence?: HighlightFence): string {
  let highlightBudget = 96 * 1024;
  const tree = toHast(markdown.parse(source), {
    clobberPrefix: `markdown-${scope}-`,
    // Preserve old behaviour: authors can show tag text but cannot create DOM.
    handlers: {
      html: (_state, node) => ({ type: 'text', value: node.value }),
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
  const imageBudget = { remaining: 16 };
  if (tree.type === 'root') tree.children = tree.children.flatMap((node) =>
    node.type === 'doctype' ? [] : prepare([node], `markdown-${scope}-footnote-label`, imageBudget, repository),
  );
  return toHtml(tree, { allowDangerousHtml: false });
}
