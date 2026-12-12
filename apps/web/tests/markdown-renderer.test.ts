import { cleanup, render } from '@testing-library/svelte';
import { afterEach, expect, it } from 'vitest';
import { renderMarkdown } from '../src/lib/markdown';
import { trustedReadmeBadge } from '../src/lib/repositories/readme-html';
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

it('renders allowlisted README HTML and scoped GitHub-style heading links without forwarding raw attributes', () => {
  const repository = {
    repositoryHref: '/n/repo',
    repositoryId: 'ff695e18-ec31-4c99-9e96-1a5cbf5ea795',
    revision: 'a'.repeat(64),
    path: 'README.md',
    allowTrustedBadges: true,
  };
  const output = renderMarkdown([
    '<p align="center"><img src="branding/logo.svg" width="104" height="104" alt="Forge logo" onerror="oops"></p>',
    '',
    '<h1 align="center" id="constructor" style="color: red">Forge</h1>',
    '',
    '<p align="center"><a href="LICENSE"><strong>Licence</strong></a> · <a href="#features">Features</a> · <a href="#features-1">More features</a></p>',
    '',
    '## Features',
    '',
    '## Features',
    '',
    'Some <strong>bold</strong> with *Markdown* and <a href="jav&#x61;script:alert(1)">unsafe</a>.',
    '',
    '<svg><animate attributeName="href" values="javascript:alert(1)"></animate></svg><script>alert(1)</script><iframe src="https://invalid.test/embed"></iframe>',
    '',
    '<form action="/api/v1/private"><input name="x"><button>Send</button></form>',
    '',
    '<p><img src="https://invalid.test/not-allowed" alt="Remote fallback"><img src="https://img.shields.io/badge/license-GPLv3-blue" alt="Static badge" srcset="https://invalid.test/pixel"></p>',
    '',
    '<p><img src="https://img.shields.io/endpoint?url=https://invalid.test" alt="Dynamic fallback"><img src="https://img.shields.io/badge/a-b-c?logo=foo" alt="Query fallback"></p>',
  ].join('\n'), 'html', repository);
  const container = document.createElement('div');
  container.innerHTML = output;
  const logo = container.querySelector('img[alt="Forge logo"]');
  const heading = container.querySelector('h1');
  expect(heading?.getAttribute('align')).toBe('center');
  expect(heading?.id).toBe('markdown-html-heading-forge');
  expect(logo?.getAttribute('width')).toBe('104');
  expect(logo?.getAttribute('height')).toBe('104');
  expect(logo?.getAttribute('onerror')).toBeNull();
  expect(new URL(logo?.getAttribute('src') ?? '', 'https://forge.test').searchParams.get('path')).toBe('branding/logo.svg');
  expect(container.querySelector('a strong')?.textContent).toBe('Licence');
  const license = container.querySelector('a[href*="file=LICENSE"]');
  expect(license?.getAttribute('href')).toContain(`revision=${repository.revision}`);
  expect(container.querySelector('a[href="#markdown-html-heading-features"]')?.textContent).toBe('Features');
  expect(container.querySelector('a[href="#markdown-html-heading-features-1"]')?.textContent).toBe('More features');
  expect(container.querySelector('h2[id$="features-1"]')?.textContent).toBe('Features');
  expect(container.querySelector('p strong em')).toBeNull();
  expect(container.querySelector('a[href^="javascript:"], script, iframe, svg, animate, form, [style], [srcset], [onerror]')).toBeNull();
  const badge = container.querySelector('img[alt="Static badge"]');
  expect(badge?.getAttribute('crossorigin')).toBe('anonymous');
  expect(badge?.getAttribute('referrerpolicy')).toBe('no-referrer');
  expect(container.querySelectorAll('img')).toHaveLength(2);
  expect(container.textContent).toContain('Dynamic fallback');
  expect(container.textContent).toContain('Query fallback');
  expect(container.textContent).not.toContain('alert(1)');
  expect(renderMarkdown('![badge](https://img.shields.io/badge/license-GPLv3-blue)', 'off', { ...repository, allowTrustedBadges: false })).not.toContain('<img');
});

it('shows the current Main CI badge for new and historical VersionLab READMEs', () => {
  const github = 'https://github.com/Open-VCS/VersionLab/actions/workflows/ci.yml/badge.svg';
  const shields = 'https://img.shields.io/github/actions/workflow/status/Open-VCS/VersionLab/ci.yml?branch=main';
  expect(trustedReadmeBadge(`${github}?branch=main`)).toBe(shields);
  expect(trustedReadmeBadge(`${github}?branch=Dev`)).toBe(shields);
  expect(trustedReadmeBadge(`${github}?branch=another`)).toBeNull();
});
