import { addCodeBranch } from './public-code';
import { maxVisibleSourceLines, restoreSourceRange } from './source-lines';

export type RepositoryMarkdownContext = {
  readonly repositoryHref: string;
  readonly repositoryId?: string;
  readonly allowTrustedBadges?: boolean;
  readonly path: string;
  readonly revision?: string;
  readonly branch?: string | null;
  readonly codeBranch?: string;
};

const hasControl = (value: string): boolean =>
  Array.from(value).some((character) => {
    const code = character.charCodeAt(0);
    return code < 32 || code === 127;
  });

function decodeSegment(raw: string): string | null {
  try {
    const segment = decodeURIComponent(raw);
    return segment.includes('/') || segment.includes('\\') || hasControl(segment) ? null : segment;
  } catch {
    return null;
  }
}

function safeRepositoryHref(value: string): boolean {
  const parts = value.split('/');
  if (parts.length !== 3 || parts[0] !== '') return false;
  return parts.slice(1).every((part) => {
    if (!/^[\w.%~-]+$/.test(part)) return false;
    const segment = decodeSegment(part);
    return segment !== null && segment !== '.' && segment !== '..';
  });
}

/** Resolve a relative Markdown path without escaping the repository root. */
export function resolveRelativeMarkdownPath(href: string, documentPath: string) {
  if (hasControl(href) || /^[a-z][a-z0-9+.-]*:/i.test(href) || /^[\\/?#]/.test(href)) return null;
  const hashAt = href.indexOf('#');
  const hash = hashAt < 0 ? '' : href.slice(hashAt);
  const beforeHash = hashAt < 0 ? href : href.slice(0, hashAt);
  const queryAt = beforeHash.indexOf('?');
  const pathname = queryAt < 0 ? beforeHash : beforeHash.slice(0, queryAt);
  const query = new URLSearchParams(queryAt < 0 ? '' : beforeHash.slice(queryAt + 1));
  const segments = documentPath.split('/').slice(0, -1);
  if (!pathname || segments.some((part) => !part || part === '.' || part === '..' || part.includes('\\') || hasControl(part))) return null;

  const rawSegments = pathname.split('/');
  const directory = pathname.endsWith('/') || rawSegments.at(-1) === '.' || rawSegments.at(-1) === '..';
  if (pathname.endsWith('/')) rawSegments.pop();
  for (const raw of rawSegments) {
    const part = decodeSegment(raw);
    if (!part) return null;
    if (part === '.') continue;
    if (part === '..') {
      if (segments.length === 0) return null;
      segments.pop();
    } else segments.push(part);
  }

  return { path: segments.join('/'), segments, directory, query, hash };
}

/** Translate a relative Markdown destination into the current repository viewer. */
export function resolveRepositoryMarkdownLink(href: string, context: RepositoryMarkdownContext): string | null {
  if (!safeRepositoryHref(context.repositoryHref)) return null;
  const target = resolveRelativeMarkdownPath(href, context.path);
  if (!target) return null;
  const { path, segments, directory, query, hash } = target;
  const params = new URLSearchParams();
  if (context.branch) params.set('branch', context.branch);
  if (context.revision) params.set('revision', context.revision);
  if (directory) {
    if (path) params.set('path', path);
  } else {
    if (!path) return null;
    const parent = segments.slice(0, -1).join('/');
    if (parent) params.set('path', parent);
    params.set('file', path);
    const range = restoreSourceRange(query, hash, maxVisibleSourceLines);
    if (range) {
      params.set('line', String(range.start));
      if (range.end !== range.start) params.set('end', String(range.end));
    }
  }
  // The browser handles percent-encoding for the fragment. Keep its existing
  // #L syntax so a copied link is also useful outside the running view.
  const search = params.toString();
  return `${context.repositoryHref}${search ? `?${search}` : ''}${hash}`;
}

/** Resolve only a relative repository image at the Markdown document's exact pin. */
export function resolveRepositoryMarkdownImage(src: string, context: RepositoryMarkdownContext): string | null {
  const { repositoryId, revision } = context;
  if (!repositoryId || !/^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/i.test(repositoryId)
    || !revision || !/^[a-f0-9]{64}$/i.test(revision) || /[?#]/.test(src)) return null;
  const resolved = resolveRepositoryMarkdownLink(src, context);
  if (!resolved) return null;
  const path = new URLSearchParams(resolved.slice(context.repositoryHref.length)).get('file');
  if (!path || !/\.(?:png|jpe?g|svg)$/i.test(path)) return null;
  const params = new URLSearchParams({ path, revision, preview: 'markdown' });
  addCodeBranch(params, context.codeBranch);
  return `/api/v1/repos/${encodeURIComponent(repositoryId)}/raw?${params}`;
}
