<script lang="ts">
  import { renderMarkdown } from '$lib/markdown';
  import type { RepositoryMarkdownContext } from '$lib/repositories/markdown-links';

  type Props = { readonly source: string; readonly compact?: boolean; readonly repository?: RepositoryMarkdownContext };
  let { source, compact = false, repository }: Props = $props();
  const blocks = $derived(renderMarkdown(source, repository));
</script>

<article class="markdown-body" class:compact={compact}>
  {#each blocks as block, index (`${block.kind}-${index}`)}
    {#if block.kind === 'heading'}
      <svelte:element this={`h${block.level}`}>
        {#each block.parts as part, partIndex (`${part.kind}-${partIndex}`)}{@render inline(part)}{/each}
      </svelte:element>
    {:else if block.kind === 'paragraph'}
      <p>{#each block.parts as part, partIndex (`${part.kind}-${partIndex}`)}{@render inline(part)}{/each}</p>
    {:else if block.kind === 'quote'}
      <blockquote><p>{#each block.parts as part, partIndex (`${part.kind}-${partIndex}`)}{@render inline(part)}{/each}</p></blockquote>
    {:else if block.kind === 'code'}
      <pre><code>{block.value}</code></pre>
    {:else if block.kind === 'rule'}
      <hr />
    {:else if block.kind === 'table'}
      <div class="table-scroll">
        <table>
          <thead><tr>{#each block.headings as parts, column (column)}
            <th scope="col">{#each parts as part, partIndex (partIndex)}{@render inline(part)}{/each}</th>
          {/each}</tr></thead>
          <tbody>{#each block.rows as row, rowIndex (rowIndex)}
            <tr>{#each row as parts, column (column)}
              <td>{#each parts as part, partIndex (partIndex)}{@render inline(part)}{/each}</td>
            {/each}</tr>
          {/each}</tbody>
        </table>
      </div>
    {:else if block.ordered}
      <ol>{#each block.items as item, itemIndex (`item-${itemIndex}`)}<li>{#each item as part, partIndex (`${part.kind}-${partIndex}`)}{@render inline(part)}{/each}</li>{/each}</ol>
    {:else}
      <ul>{#each block.items as item, itemIndex (`item-${itemIndex}`)}<li>{#each item as part, partIndex (`${part.kind}-${partIndex}`)}{@render inline(part)}{/each}</li>{/each}</ul>
    {/if}
  {/each}
</article>

{#snippet inline(part: import('$lib/markdown').InlinePart)}
  {#if part.kind === 'link'}<a href={part.href} rel="nofollow noopener noreferrer">{part.label}</a>
  {:else if part.kind === 'code'}<code>{part.value}</code>
  {:else if part.kind === 'strong'}<strong>{part.value}</strong>
  {:else if part.kind === 'emphasis'}<em>{part.value}</em>
  {:else if part.kind === 'strike'}<del>{part.value}</del>
  {:else}{part.value}{/if}
{/snippet}

<style>
  .markdown-body { max-width: 78ch; padding: var(--space-6); color: var(--color-ink-1); font: var(--type-body) var(--font-ui); line-height: 1.7; overflow-wrap: anywhere; }
  .compact { max-width: 100%; padding: 0; }
  .compact > :global(:last-child) { margin-bottom: 0; }
  .table-scroll { overflow-x: auto; margin: 0 0 1em; }
  table { border-collapse: collapse; }
  th, td { text-align: start; min-width: 4rem; padding: var(--space-2) var(--space-3); border: 1px solid var(--color-line-2); }
  th { background: var(--color-surface-3); }
  .markdown-body :global(h1), .markdown-body :global(h2), .markdown-body :global(h3), .markdown-body :global(h4), .markdown-body :global(h5), .markdown-body :global(h6) { margin: 1.5em 0 .55em; color: var(--color-ink-1); line-height: 1.25; }
  .markdown-body :global(h1) { margin-top: 0; font-size: 2rem; }
  .markdown-body :global(h2) { padding-bottom: .35em; border-bottom: 1px solid var(--color-line-1); font-size: 1.5rem; }
  .markdown-body :global(p) { margin: 0 0 1em; }
  .markdown-body :global(a) { color: var(--color-signal-1); text-underline-offset: .2em; }
  .markdown-body :global(code), .markdown-body :global(pre) { font-family: var(--font-mono); }
  .markdown-body :global(code) { padding: .12em .35em; border-radius: 4px; background: var(--color-surface-3); font-size: .9em; }
  .markdown-body :global(pre) { overflow-x: auto; padding: var(--space-4); border: 1px solid var(--color-line-1); border-radius: var(--radius-control); background: var(--color-surface-1); }
  .markdown-body :global(pre code) { padding: 0; background: none; white-space: pre; }
  .markdown-body :global(blockquote) { margin: 0 0 1em; padding-left: var(--space-4); border-left: 3px solid var(--color-signal-1); color: var(--color-ink-2); }
  .markdown-body :global(ul), .markdown-body :global(ol) { padding-left: 1.5em; }
  .markdown-body :global(hr) { border: 0; border-top: 1px solid var(--color-line-1); }
</style>
