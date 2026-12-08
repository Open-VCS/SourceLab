import { cleanup, render } from '@testing-library/svelte';
import { afterEach, expect, it } from 'vitest';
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
