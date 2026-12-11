import { describe, expect, it } from 'vitest';
import { markdownEmbedPath, parseMarkdownEmbed, standaloneMarkdownEmbed } from '../src/lib/markdown-embeds';
import { markdownNodes, renderMarkdown } from '../src/lib/markdown';

const id = 'jNQXAC9IVRw';
const design = 'nrPSsILSYjesyc5UHjYYa4';

describe('fixed-provider Markdown embeds', () => {
  it.each([
    `https://youtube.com/watch?v=${id}&t=30&origin=invalid`,
    `https://www.youtube.com/shorts/${id}`,
    `https://www.youtube.com/live/${id}`,
    `https://m.youtube.com/watch?v=${id}`,
    `https://youtu.be/${id}`,
  ])('admits just the exact video identifier from %s', (url) => {
    const item = parseMarkdownEmbed(url);
    expect(item).toEqual({ provider: 'youtube', kind: 'video', id });
    expect(item && markdownEmbedPath(item)).toBe(`/api/v1/markdown-embeds/youtube/video/${id}`);
  });

  it.each(['design', 'board', 'proto'])('admits a Figma %s identifier without title or file parameters', (kind) => {
    const item = parseMarkdownEmbed(`https://www.figma.com/${kind}/${design}/Title?node-id=1-2&literal=private#note`);
    expect(item).toEqual({ provider: 'figma', kind, id: design });
    expect(item && markdownEmbedPath(item)).toBe(`/api/v1/markdown-embeds/figma/${kind}/${design}`);
  });

  it.each([
    `http://www.youtube.com/watch?v=${id}`,
    `https://www.youtube.com.evil.example/watch?v=${id}`,
    `https://www.youtube.com:443/watch?v=${id}`,
    `https://evil.example@www.youtube.com/watch?v=${id}`,
    `https://www.youtube.com@evil.example/watch?v=${id}`,
    `https://www.youtube.com/watch?v=${id}&v=${id}`,
    `https://youtu.be/${id}%2Fanother`,
    `https://youtu.be/ ${id}`,
    `https://www.figma.com/embed?url=https://evil.example/${design}`,
    `https://www.figma.com./design/${design}`,
    `https://embed.figma.com/design/${design}`,
    `https://www.figma.com/design/${design}%2Fanother`,
    `https://www.figma.com/make/${design}`,
  ])('rejects unsafe or non-item URLs: %s', (url) => {
    expect(parseMarkdownEmbed(url)).toBeUndefined();
  });

  it('offers UI only for a safe standalone link; plain renderer never creates iframe markup', () => {
    const url = `https://www.youtube.com/watch?v=${id}`;
    const source = [
      `[Standalone](${url})`,
      `See [Inline video](${url}) for details.`,
      `![External image](${url})`,
      `<iframe src="${url}"></iframe>`,
    ].join('\n\n');
    expect(markdownNodes(source, 'docs').map(standaloneMarkdownEmbed).filter(Boolean)).toEqual([
      { provider: 'youtube', kind: 'video', id },
    ]);
    const markup = renderMarkdown(source, 'docs');
    expect(markup).toContain(`href="${url}"`);
    expect(markup).not.toContain('<iframe');
    expect(markup).not.toContain('<img');
  });
});
