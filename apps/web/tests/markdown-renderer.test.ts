import { cleanup, render } from '@testing-library/svelte';
import { afterEach, expect, it } from 'vitest';
import { renderMarkdown } from '../src/lib/markdown';
import MarkdownView from '../src/lib/components/MarkdownView.svelte';

afterEach(cleanup);

it('renders nested Markdown, reference links, GFM task lists and tables', () => {
  const view = render(MarkdownView, {
    source: [
      '# Notes',
      '> **bold with *emphasis*** and [`Source`][docs]',
      '',
      '3. Parent',
      '   - [x] Child with ~~old~~ status',
      '',
      '| Header | Description |',
      '| :--- | ---: |',
      '| Item | some value |',
      '',
      '[docs]: https://example.test/guide',
    ].join('\n'),
  });
  expect(view.getByRole('heading', { name: 'Notes' }).tagName).toBe('H1');
  expect(view.container.querySelector('blockquote strong em')?.textContent).toBe('emphasis');
  expect(view.getByRole('link', { name: 'Source' }).getAttribute('href')).toBe('https://example.test/guide');
  expect(view.container.querySelector('ol[start="3"] ul del')?.textContent).toBe('old');
  const task = view.getByRole('checkbox');
  expect(task.hasAttribute('checked')).toBe(true);
  expect(task.hasAttribute('disabled')).toBe(true);
  expect(view.getByRole('table').parentElement?.classList.contains('table-scroll')).toBe(true);
  expect(view.getByRole('columnheader', { name: 'Description' }).getAttribute('scope')).toBe('col');
});

it('escapes literal HTML, does not embed remote images, and renders only allowed links', () => {
  const view = render(MarkdownView, {
    source: [
      'Literal <mark>text</mark> and ![External image](https://example.test/picture.png).',
      '',
      '[Not a web link](ftp://example.test/file) [Contact](mailto:help@example.test)',
      '',
      'https://example.test/help',
    ].join('\n'),
  });
  expect(view.container.textContent).toContain('<mark>text</mark>');
  expect(view.container.querySelector('mark, img')).toBeNull();
  expect(view.container.textContent).toContain('External image');
  expect(view.queryByRole('link', { name: 'Not a web link' })).toBeNull();
  expect(view.getByRole('link', { name: 'Contact' }).getAttribute('rel')).toBe('nofollow noopener noreferrer');
  expect(view.getByRole('link', { name: 'https://example.test/help' }).getAttribute('href')).toBe('https://example.test/help');
});

it('gives each rendered discussion its own footnote targets and label', () => {
  const source = 'Hello[^reference]\n\n[^reference]: Notes';
  const first = render(MarkdownView, { source });
  const second = render(MarkdownView, { source });
  const getReference = (container: HTMLElement) => container.querySelector('a[data-footnote-ref]');
  const firstLink = getReference(first.container);
  const secondLink = getReference(second.container);
  expect(firstLink?.getAttribute('href')).not.toBe(secondLink?.getAttribute('href'));
  for (const [view, link] of [[first, firstLink], [second, secondLink]] as const) {
    const target = link?.getAttribute('href')?.slice(1);
    const label = link?.getAttribute('aria-describedby');
    expect(target && document.getElementById(target)?.textContent).toContain('Notes');
    expect(label && view.container.contains(document.getElementById(label))).toBe(true);
  }
});

it('uses only same-repository, revision-pinned image URLs with a per-document bound', () => {
  const repository = {
    repositoryHref: '/n/repo',
    repositoryId: 'ff695e18-ec31-4c99-9e96-1a5cbf5ea795',
    revision: 'a'.repeat(64),
    path: 'docs/README.md',
  };
  const output = renderMarkdown([
    '![architecture](architecture.svg)',
    '![outside](https://evil.invalid/x.svg)',
    '![escaped root](../../logo.png)',
    '![query](logo.png?revision=branch)',
    ...Array.from({ length: 16 }, (_, i) => `![diagram ${i}](diagram-${i}.jpg)`),
  ].join('\n\n'), 'preview', repository);
  const container = document.createElement('div');
  container.innerHTML = output;
  const images = container.querySelectorAll('img');
  expect(images).toHaveLength(16);
  const first = images[0];
  if (!first) throw new Error('Missing pinned architecture image');
  const path = new URL(first.src);
  expect(path.pathname).toBe(`/api/v1/repos/${repository.repositoryId}/raw`);
  expect(path.searchParams.get('path')).toBe('docs/architecture.svg');
  expect(path.searchParams.get('revision')).toBe(repository.revision);
  expect(path.searchParams.get('preview')).toBe('markdown');
  expect(first.alt).toBe('architecture');
  expect(container.textContent).toContain('outside');
  expect(container.textContent).toContain('escaped root');
  expect(container.textContent).toContain('diagram 15');
  expect(renderMarkdown('![arch](architecture.svg)', 'preview', { ...repository, revision: 'Dev' })).not.toContain('<img');
});
