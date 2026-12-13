import { describe, expect, it } from 'vitest';
import { renderMarkdown } from '$lib/markdown';
import { wikiMarkdownLink } from '$lib/repositories/wiki-markdown';

const wiki = '/river/studio/wiki';
const pageHref = (page: string) => page === 'Home.md' ? wiki : `${wiki}?${new URLSearchParams({ page })}`;
const resolve = (href: string) => wikiMarkdownLink(href, 'Guides/Install.md', pageHref);

describe('native wiki Markdown destinations', () => {
  it('opens sibling and parent pages with exact path spelling and headings', () => {
    expect(resolve('./Set%20up.md#linux')).toBe(wiki + '?page=Guides%2FSet+up.md#linux');
    expect(resolve('../Home.md#overview')).toBe(wiki + '#overview');
  });

  it('never preserves query arguments supplied by the source', () => {
    expect(resolve('Page.md?page=Other.md&revision=123#files')).toBe(wiki + '?page=Guides%2FPage.md#files');
  });

  it.each(['../../outside.md', '%2e%2e/%2e%2e/outside.md', 'A%2fB.md', 'A%5cB.md', 'A%00.md', 'A%ZZ.md', 'Image.png', 'Folder/', '.hidden.md', 'a*.md', '//example.org/Page.md'])('does not translate %s', (href) => {
    expect(resolve(href)).toBeNull();
  });

  it('leaves raw HTML inert while supporting scoped in-page headings', () => {
    const html = renderMarkdown(
      '## Heading\n\n[Jump](#heading) [Docs](https://example.org)\n\n<img src="https://example.org/private.png">',
      'wiki', undefined, undefined, resolve,
    );
    expect(html).toContain('href="#markdown-wiki-heading-heading"');
    expect(html).toContain('href="https://example.org"');
    expect(html).not.toContain('<img');
  });
});
