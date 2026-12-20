<script lang="ts">
  import { tick } from 'svelte';
  import type { ElementContent } from 'hast';
  import { type HighlightFence, type RelativeMarkdownLink, renderMarkdown, markdownNodes } from '$lib/markdown';
  import MarkdownEmbed from './MarkdownEmbed.svelte';
  import { markdownEmbedEnabled, refreshMarkdownEmbedPolicy } from '$lib/markdown-embed-policy.svelte';
  import { markdownEmbedPath, mayContainMarkdownEmbed, standaloneMarkdownEmbed } from '$lib/markdown-embeds';
  import { previewPlugins } from '$lib/preview-plugins.svelte';
  import { fragmentText, repositoryHeadingId, safeDOMAttributes } from '$lib/repositories/readme-html';
  import type { RepositoryMarkdownContext } from '$lib/repositories/markdown-links';

  type Props = { readonly source: string; readonly compact?: boolean; readonly repository?: RepositoryMarkdownContext; readonly relativeLink?: RelativeMarkdownLink };
  let { source, compact = false, repository, relativeLink }: Props = $props();
  const scope = $props.id();
  let highlighter = $state.raw<HighlightFence>();
  $effect(() => {
    if (!source.includes('```') && !source.includes('~~~')) return;
    let active = true;
    void import('$lib/repositories/syntax-highlight').then(({ highlightFence }) => {
      if (active) highlighter = highlightFence;
    }).catch(() => {});
    return () => { active = false; };
  });
  const context = $derived(repository ? {
    ...repository,
    repositoryId: previewPlugins.visible('raster') ? repository.repositoryId : undefined,
    allowTrustedBadges: previewPlugins.visible('raster'),
  } : undefined);
  const nodes = $derived(context || relativeLink || mayContainMarkdownEmbed(source)
    ? markdownNodes(source, scope, context, highlighter, relativeLink) : undefined);
  const content = $derived.by(() => {
    let remaining = 4;
    return nodes?.map((node) => {
      const embed = remaining > 0 ? standaloneMarkdownEmbed(node) : undefined;
      if (embed) remaining--;
      return { node, embed };
    });
  });
  const html = $derived(nodes ? '' : renderMarkdown(source, scope, undefined, highlighter));
  $effect(() => {
    if (content?.some(({ embed }) => embed)) refreshMarkdownEmbedPolicy();
  });
  let body: HTMLElement;
  $effect(() => {
    if (!(context || relativeLink) || !nodes?.length) return;
    const scrollToUnscopedHeading = () => {
      const hash = fragmentText(window.location.hash.slice(1));
      if (!hash) return;
      const heading = document.getElementById(repositoryHeadingId(scope, hash));
      if (heading && body?.contains(heading)) heading.scrollIntoView();
    };
    void tick().then(scrollToUnscopedHeading);
    window.addEventListener('hashchange', scrollToUnscopedHeading);
    return () => window.removeEventListener('hashchange', scrollToUnscopedHeading);
  });
</script>

{#snippet repositoryNode(node: ElementContent)}
  {#if node.type === 'text'}
    {node.value}
  {:else if node.type === 'element'}
    {@const attributes = safeDOMAttributes(node.properties)}
    {#if ['img', 'br', 'hr', 'input'].includes(node.tagName)}
      <svelte:element this={node.tagName} {...attributes} />
    {:else}
      <svelte:element this={node.tagName} {...attributes}>
        {#each node.children as child}
          {@render repositoryNode(child)}
        {/each}
      </svelte:element>
    {/if}
  {/if}
{/snippet}

<article bind:this={body} class="markdown-body syntax-code" class:compact={compact}>
  {#if content}
    {#each content as { node, embed }}
      {@render repositoryNode(node)}
      {#if embed && markdownEmbedEnabled(embed.provider)}
        {#key markdownEmbedPath(embed)}
          <MarkdownEmbed {embed} />
        {/key}
      {/if}
    {/each}
  {:else}
    {@html html}
  {/if}
</article>

<style>
  .markdown-body { max-width: 78ch; padding: var(--space-6); color: var(--color-ink-1); font: var(--type-body) var(--font-ui); line-height: 1.7; overflow-wrap: anywhere; }
  .compact { max-width: 100%; padding: 0; }
  .compact > :global(:last-child) { margin-bottom: 0; }
  .markdown-body :global(.table-scroll) { overflow-x: auto; margin: 0 0 1em; }
  .markdown-body :global(table) { border-collapse: collapse; }
  .markdown-body :global(th), .markdown-body :global(td) { text-align: start; min-width: 4rem; padding: var(--space-2) var(--space-3); border: var(--border-width) solid var(--color-line-2); }
  .markdown-body :global(th) { background: var(--color-surface-3); }
  .markdown-body :global(h1), .markdown-body :global(h2), .markdown-body :global(h3), .markdown-body :global(h4), .markdown-body :global(h5), .markdown-body :global(h6) { margin: 1.5em 0 .55em; color: var(--color-ink-1); line-height: 1.25; }
  .markdown-body :global(h1) { margin-top: 0; font-size: 2rem; }
  .markdown-body :global(h2) { padding-bottom: .35em; border-bottom: var(--border-width) solid var(--color-line-1); font-size: 1.5rem; }
  .markdown-body :global(p) { margin: 0 0 1em; }
  .markdown-body :global(img) { max-width: 100%; height: auto; vertical-align: middle; }
  .markdown-body :global(a) { color: var(--color-signal-1); text-underline-offset: .2em; }
  .markdown-body :global(code), .markdown-body :global(pre) { font-family: var(--font-mono); }
  .markdown-body :global(code) { padding: .12em .35em; border-radius: var(--radius-control); background: var(--color-surface-3); font-size: .9em; }
  .markdown-body :global(pre) { overflow-x: auto; padding: var(--space-4); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); background: var(--color-surface-1); }
  .markdown-body :global(pre code) { padding: 0; background: none; white-space: pre; }
  .markdown-body :global(blockquote) { margin: 0 0 1em; padding-left: var(--space-4); border-left: 3px solid var(--color-signal-1); color: var(--color-ink-2); }
  .markdown-body :global(ul), .markdown-body :global(ol) { padding-left: 1.5em; }
  .markdown-body :global(hr) { border: 0; border-top: var(--border-width) solid var(--color-line-1); }
</style>
