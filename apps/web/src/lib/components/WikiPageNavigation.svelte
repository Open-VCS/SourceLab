<script lang="ts">
  let { pages, selected, href, limited }: {
    pages: string[];
    selected: string;
    href: (file: string) => string;
    limited: boolean;
  } = $props();

  // Keep short indexes quick to scan without putting long lists before the document.
  const inlinePageLimit = 5;
  const inputID = $props.id();
  let query = $state('');
  const entries = $derived([
    { file: 'Home.md', label: 'Home' },
    ...pages.map((file) => ({ file, label: file.slice(0, -3) })),
  ]);
  const words = $derived(query.toLowerCase().trim().split(/\s+/).filter(Boolean));
  const matches = $derived(entries.filter(({ file }) => {
    const path = file.toLowerCase();
    return words.every((word) => path.includes(word));
  }));
</script>

{#snippet pageIndex()}
  <div class="index-links">
    {#if pages.length}
      <div class="filter">
        <label for={inputID}>Filter wiki pages</label>
        <input id={inputID} type="search" bind:value={query} maxlength="240" placeholder="Find a page path" />
      </div>
    {/if}
    <nav aria-label="Wiki pages">
      {#each matches as { file, label } (file)}
        <a href={href(file)} aria-current={selected === file ? 'page' : undefined}>{label}</a>
      {/each}
    </nav>
    {#if !matches.length}
      <p role="status">No indexed page paths match.</p>
    {/if}
  </div>
{/snippet}

<div class="page-index">
  {#if entries.length > inlinePageLimit}
    <details>
      <summary>Browse wiki pages ({entries.length})</summary>
      {@render pageIndex()}
    </details>
  {:else}
    {@render pageIndex()}
  {/if}
  {#if limited}
    <p>The page list is incomplete. You can still open pages by their direct links.</p>
  {/if}
</div>

<style>
  .page-index, .index-links, .filter { display: grid; gap: var(--space-2); min-width: 0; }
  summary { width: fit-content; max-width: 100%; box-sizing: border-box; min-height: 40px; padding: var(--space-2) var(--space-3); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); cursor: pointer; }
  details .index-links { margin-block-start: var(--space-2); }
  .filter { justify-self: start; width: min(100%, 22rem); }
  label { color: var(--color-ink-2); font: 600 var(--type-meta) var(--font-ui); }
  input { box-sizing: border-box; width: 100%; min-height: 40px; padding: var(--space-2) var(--space-3); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); background: var(--color-surface-2); color: var(--color-ink-1); }
  nav { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  nav a { padding: var(--space-2) var(--space-3); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); overflow-wrap: anywhere; color: var(--color-ink-1); }
  nav a[aria-current="page"] { border-color: var(--color-signal-1); }
  p { margin: 0; color: var(--color-ink-2); }
</style>
