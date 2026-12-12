import GithubSlugger from 'github-slugger';
import type { ElementContent, Properties, Root, RootContent } from 'hast';
import { raw } from 'hast-util-raw';

const allowedTags = new Set([
  'a', 'b', 'blockquote', 'br', 'caption', 'code', 'dd', 'del', 'div', 'dl', 'dt', 'em',
  'h1', 'h2', 'h3', 'h4', 'h5', 'h6', 'hr', 'i', 'img', 'input', 'kbd', 'li', 'mark',
  'ol', 'p', 'pre', 's', 'samp', 'section', 'span', 'strong', 'sub', 'sup', 'table', 'tbody',
  'td', 'th', 'thead', 'tr', 'ul',
]);

// These elements can change parsing context or carry non-document content.
// Never move their children into a rendered repository document.
const discardSubtree = new Set([
  'applet', 'audio', 'base', 'button', 'canvas', 'embed', 'form', 'frame', 'frameset',
  'iframe', 'link', 'math', 'meta', 'noembed', 'noframes', 'noscript', 'object', 'plaintext',
  'script', 'select', 'source', 'style', 'svg', 'template', 'textarea', 'title', 'track', 'video', 'xmp',
]);

const headingTag = /^h[1-6]$/;
const safeAlignment = new Set(['left', 'center', 'right']);
const gfmClasses = new Set(['contains-task-list', 'task-list-item', 'footnotes', 'sr-only', 'data-footnote-backref']);

export const repositoryHeadingId = (scope: string, fragment: string) =>
  `markdown-${scope}-heading-${fragment}`;

export const fragmentText = (fragment: string): string | null => {
  try {
    return decodeURIComponent(fragment);
  } catch {
    return null;
  }
};

const validSize = (value: unknown): value is number =>
  typeof value === 'number' && Number.isInteger(value) && value >= 1 && value <= 2048;

function textContent(nodes: ElementContent[]): string {
  return nodes.map((node) => node.type === 'text' ? node.value
    : node.type === 'element' && node.tagName === 'img' ? String(node.properties.alt ?? '')
      : node.type === 'element' ? textContent(node.children) : '').join('');
}

/** Parse in memory without browser networking. Rebuild every author-controlled
 * element/attribute from a small inert allowlist; never forward source HTML. */
export function parseRepositoryHTML(tree: Root, scope: string): { nodes: ElementContent[]; headings: Set<string> } {
  const parsed = raw(tree);
  if (parsed.type !== 'root') return { nodes: [], headings: new Set() };
  const slugger = new GithubSlugger();
  const headings = new Set<string>();
  const footnotePrefix = `markdown-${scope}-fn`;
  let remaining = 20_000;
  function accept(node: RootContent, depth: number): ElementContent[] {
    if (remaining-- <= 0 || depth > 64) return [];
    if (node.type === 'text') return [{ type: 'text', value: node.value }];
    if (node.type !== 'element' || discardSubtree.has(node.tagName)) return [];
    const { tagName } = node;
    if (tagName === 'input' && (node.properties.type !== 'checkbox' || node.properties.disabled !== true)) return [];
    const children = node.children.flatMap((child) => accept(child, depth + 1));
    if (!allowedTags.has(tagName)) return children;

    const source = node.properties;
    const props: Properties = {};
    if (typeof source.align === 'string' && safeAlignment.has(source.align)
        && (headingTag.test(tagName) || ['div', 'p', 'td', 'th'].includes(tagName))) props.align = source.align;
    if (tagName === 'a') {
      if (typeof source.href === 'string') props.href = source.href;
      if (typeof source.title === 'string') props.title = source.title;
      if ('dataFootnoteRef' in source) props.dataFootnoteRef = true;
      if ('dataFootnoteBackref' in source) props.dataFootnoteBackref = true;
    } else if (tagName === 'img') {
      if (typeof source.src === 'string') props.src = source.src;
      if (typeof source.alt === 'string') props.alt = source.alt;
      if (validSize(source.width)) props.width = source.width;
      if (validSize(source.height)) props.height = source.height;
    } else if (tagName === 'input') {
      props.type = 'checkbox';
      props.disabled = true;
      props.checked = source.checked === true;
    } else if (tagName === 'ol' && typeof source.start === 'number' && Number.isSafeInteger(source.start)) {
      props.start = source.start;
    }
    if (tagName === 'section' && 'dataFootnotes' in source) props.dataFootnotes = true;
    if ((tagName === 'a' || tagName === 'li') && typeof source.id === 'string'
        && source.id.startsWith(footnotePrefix) && /^[a-zA-Z0-9:_%-]{1,240}$/.test(source.id)) props.id = source.id;
    if (Array.isArray(source.className)) {
      const classes = source.className.filter((name) => typeof name === 'string'
        && (gfmClasses.has(name) || (tagName === 'code' && /^language-[\w+-]+$/.test(name))
          || (tagName === 'span' && /^hljs-[\w-]+$/.test(name))));
      if (classes.length) props.className = classes;
    }
    if (headingTag.test(tagName)) {
      if (source.id === 'footnote-label') {
        props.id = 'footnote-label';
      } else {
        const slug = slugger.slug(textContent(children).trim());
        if (slug) {
          headings.add(slug);
          props.id = repositoryHeadingId(scope, slug);
        }
      }
    }
    return [{ type: 'element', tagName, properties: props, children }];
  }
  return { nodes: parsed.children.flatMap((node) => accept(node, 0)), headings };
}

/** Credential-free badges under Raster policy. GitHub's image endpoint
 * has no CORS support. Only our public dogfood badge has a documented
 * Shields equivalent; do not send an arbitrary GitHub repo/branch to Shields. */
export function trustedReadmeBadge(src: string): string | null {
  const VersionLabCI = 'https://github.com/Open-VCS/VersionLab/actions/workflows/ci.yml/badge.svg';
  if (src === `${VersionLabCI}?branch=main` || src === `${VersionLabCI}?branch=Dev`) {
    return 'https://img.shields.io/github/actions/workflow/status/Open-VCS/VersionLab/ci.yml?branch=main';
  }
  return /^https:\/\/img\.shields\.io\/badge\/[A-Za-z0-9_]{1,64}-[A-Za-z0-9_]{1,64}-[A-Za-z0-9]{1,20}$/.test(src) ? src : null;
}

/** Attribute names here are implementation-owned. No author property bags
 * are passed to a live DOM element. URL values were resolved separately. */
export function safeDOMAttributes(props: Properties): Record<string, string | number | boolean | undefined> {
  return {
    // Set the request policy before setting or changing an image URL.
    referrerpolicy: typeof props.referrerPolicy === 'string' ? props.referrerPolicy : undefined,
    crossorigin: typeof props.crossOrigin === 'string' ? props.crossOrigin : undefined,
    id: typeof props.id === 'string' ? props.id : undefined,
    class: Array.isArray(props.className) ? props.className.join(' ') : undefined,
    align: typeof props.align === 'string' ? props.align : undefined,
    href: typeof props.href === 'string' ? props.href : undefined,
    rel: Array.isArray(props.rel) ? props.rel.join(' ') : undefined,
    title: typeof props.title === 'string' ? props.title : undefined,
    alt: typeof props.alt === 'string' ? props.alt : undefined,
    width: validSize(props.width) ? props.width : undefined,
    height: validSize(props.height) ? props.height : undefined,
    loading: typeof props.loading === 'string' ? props.loading : undefined,
    decoding: typeof props.decoding === 'string' ? props.decoding : undefined,
    src: typeof props.src === 'string' ? props.src : undefined,
    scope: typeof props.scope === 'string' ? props.scope : undefined,
    start: typeof props.start === 'number' ? props.start : undefined,
    type: props.type === 'checkbox' ? 'checkbox' : undefined,
    disabled: props.disabled === true ? true : undefined,
    checked: props.checked === true ? true : undefined,
    'aria-label': typeof props.ariaLabel === 'string' ? props.ariaLabel : undefined,
    'aria-describedby': Array.isArray(props.ariaDescribedBy) ? props.ariaDescribedBy.join(' ') : undefined,
    'data-footnotes': props.dataFootnotes === true ? '' : undefined,
    'data-footnote-ref': props.dataFootnoteRef === true ? '' : undefined,
    'data-footnote-backref': props.dataFootnoteBackref === true ? '' : undefined,
  };
}
