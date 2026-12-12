import { cleanup, render } from '@testing-library/svelte';
import { afterEach, describe, expect, it } from 'vitest';
import MarkdownView from '../src/lib/components/MarkdownView.svelte';
import { resolveRepositoryMarkdownLink } from '../src/lib/repositories/markdown-links';

const revision = 'ab'.repeat(32);
const root = { repositoryHref: '/alice/versionlab', path: 'README.md', revision, branch: 'feature/docs' };
const nested = { ...root, path: 'Docs/Guides/README.md' };
const unroll = (href: string | null) => {
  expect(href).not.toBeNull();
  return new URL(href ?? '', 'https://versionlab.example.test/');
};

afterEach(cleanup);

describe('repository Markdown links', () => {
  it('renders the reported README link in the immutable repo view', () => {
    const view = render(MarkdownView, {
      source: 'See [Docs/FORGEJO_GAP_AUDIT.md](Docs/FORGEJO_GAP_AUDIT.md) for the gap audit.',
      repository: root,
    });
    const link = unroll(view.getByRole('link', { name: 'Docs/FORGEJO_GAP_AUDIT.md' }).getAttribute('href'));
    expect(link.pathname).toBe('/alice/versionlab');
    expect(Object.fromEntries(link.searchParams)).toEqual({
      branch: 'feature/docs', revision, path: 'Docs', file: 'Docs/FORGEJO_GAP_AUDIT.md',
    });
  });

  it('resolves sibling and parent paths, safely decodes filenames, and supports line ranges', () => {
    const link = unroll(resolveRepositoryMarkdownLink('../Source%20Files/Case%23A%3F.txt#L3-L4', nested));
    expect(link.pathname).toBe('/alice/versionlab');
    expect(link.hash).toBe('#L3-L4');
    expect(Object.fromEntries(link.searchParams)).toEqual({
      branch: 'feature/docs', revision, path: 'Docs/Source Files', file: 'Docs/Source Files/Case#A?.txt', line: '3', end: '4',
    });
    expect(unroll(resolveRepositoryMarkdownLink('./Sibling.md', nested)).searchParams.get('file')).toBe('Docs/Guides/Sibling.md');
    expect(unroll(resolveRepositoryMarkdownLink('../../README.md', nested)).searchParams.get('file')).toBe('README.md');
    expect(unroll(resolveRepositoryMarkdownLink('../', nested)).searchParams.get('path')).toBe('Docs');
  });

  it('cannot inject a different revision or path through Markdown query parameters', () => {
    const link = unroll(resolveRepositoryMarkdownLink('target?branch=evil&revision=other&file=wrong&line=18&end=23', root));
    expect(Object.fromEntries(link.searchParams)).toEqual({
      branch: 'feature/docs', revision, file: 'target', line: '18', end: '23',
    });
  });

  it('makes a source line fragment link back to the same pinned file', () => {
    const view = render(MarkdownView, {
      source: '[Source paragraph](#L12)',
      repository: nested,
    });
    const link = unroll(view.getByRole('link', { name: 'Source paragraph' }).getAttribute('href'));
    expect(link.searchParams.get('file')).toBe('Docs/Guides/README.md');
    expect(link.searchParams.get('line')).toBe('12');
    expect(link.searchParams.get('revision')).toBe(revision);
  });

  it('rejects traversal, ambiguous host paths and dangerous schemes', () => {
    for (const href of [
      '../outside', '%2e%2e/outside', '%2e%2e%2foutside', '//evil.example/a',
      '/\\evil.example/a', '%5cevil.example/a', 'nested/%2foutside', 'invalid%zz.md',
      'javascript:alert', 'data:text/html,example',
    ]) {
      expect(resolveRepositoryMarkdownLink(href, root)).toBeNull();
    }
    expect(resolveRepositoryMarkdownLink('README.md', { ...root, repositoryHref: '//evil.example/test' })).toBeNull();
    const view = render(MarkdownView, {
      source: '[Outside](//evil.example/a) [Script](javascript:alert) [Escape](../../outside)',
      repository: root,
    });
    expect(view.queryAllByRole('link')).toHaveLength(0);
  });

  it('keeps explicit safe links and does not guess repository context in discussions', () => {
    const view = render(MarkdownView, {
      source: '[File](Docs/README.md) [Home](/dashboard) [Website](https://example.test) [Section](#existing)',
    });
    expect(view.queryByRole('link', { name: 'File' })).toBeNull();
    expect(view.getByRole('link', { name: 'Home' }).getAttribute('href')).toBe('/dashboard');
    expect(view.getByRole('link', { name: 'Website' }).getAttribute('href')).toBe('https://example.test');
    expect(view.getByRole('link', { name: 'Section' }).getAttribute('href')).toBe('#existing');
  });
});
