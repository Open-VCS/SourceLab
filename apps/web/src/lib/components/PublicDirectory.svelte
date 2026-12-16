<script lang="ts">
  import { publicRepositories, type Repository } from '$lib/api/repos';
  import { repositoryPath } from '$lib/dashboard/format';
  import { instanceInfo } from '$lib/instance-info.svelte';
  import Icon from './Icon.svelte';

  const pageSize = 20;
  const lastOffset = 500;
  let query = $state('');
  let offset = $state(0);
  let rows = $state<Repository[]>([]);
  let loading = $state(true);
  let failed = $state(false);
  let paging = $state(false);
  let pageError = $state(false);
  let results = $state<HTMLElement>();
  let searchSession: AbortController | undefined;

  $effect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    const search = query.trim();
    searchSession = controller;
    loading = true;
    offset = 0;
    paging = false;
    pageError = false;
    const timer = setTimeout(async () => {
      try {
        const results = await publicRepositories(search, 0, signal);
        if (!signal.aborted) { rows = results; failed = false; }
      } catch {
        if (!signal.aborted) failed = true;
      } finally {
        if (!signal.aborted) loading = false;
      }
    }, search ? 200 : 0);
    return () => { clearTimeout(timer); controller.abort(); };
  });

  async function changePage(next: number, trigger: HTMLButtonElement): Promise<void> {
    const signal = searchSession?.signal;
    if (!signal || signal.aborted || loading || paging || next < 0 || next > lastOffset) return;
    paging = true;
    pageError = false;
    try {
      const page = await publicRepositories(query.trim(), next, signal);
      if (signal.aborted) return;
      rows = page;
      offset = next;
      // Only transfer focus if the activating control still has it. Do so
      // before the next render, which may remove that control on the last page.
      if (document.activeElement === trigger) {
        results?.focus({ preventScroll: true });
        results?.scrollIntoView({ block: 'start' });
      }
    } catch {
      if (!signal.aborted) pageError = true;
    } finally {
      if (!signal.aborted) paging = false;
    }
  }
</script>
<section class="public-directory">
  <small>{instanceInfo.name}</small>
  <h1>Public repositories</h1>
  <input type="search" maxlength="100" aria-label="Search public repositories" placeholder="Find a repository…" bind:value={query} />
  {#if loading}<p role="status">Loading repositories…</p>
  {:else if failed}<p role="alert">Could not load repositories. <a href="/sign-in">Sign in</a></p>
  {:else}
    <section aria-label="Repository results" tabindex="-1" bind:this={results}>
      {#each rows.slice(0, pageSize) as repo (repo.id)}
        <a class="entry" href={repositoryPath(repo)}><Icon name="folder" />
          <div><strong>{repo.owner} / {repo.slug}</strong>{repo.archived ? ' · Archived' : ''}
            {#if repo.description}<p>{repo.description}</p>{/if}
          </div>
        </a>
      {:else}<p role="status">{query ? 'No matching repositories.' : 'No public repositories available.'}</p>{/each}
    </section>
    {#if paging}<p role="status">Loading repositories…</p>{/if}
    {#if pageError}<p role="alert">Could not load this page. Try again.</p>{/if}
    {#if offset > 0}
      <button type="button" aria-disabled={paging || undefined}
        onclick={(event) => void changePage(offset - pageSize, event.currentTarget)}>Previous</button>
    {/if}
    {#if rows.length > pageSize && offset < lastOffset}
      <button type="button" aria-disabled={paging || undefined}
        onclick={(event) => void changePage(offset + pageSize, event.currentTarget)}>Next</button>
    {:else if rows.length > pageSize}<p>Refine your search to see more results.</p>{/if}
  {/if}
</section>
<style>
  .public-directory { width: min(940px,100% - 40px); margin: var(--space-12) auto; overflow-wrap: anywhere; }
  small, .entry:hover { color: var(--color-signal-1); }
  h1 { margin: var(--space-2) 0 var(--space-6); }
  input { width: 100%; margin-bottom: var(--space-5); }
  .entry { display: flex; gap: var(--space-3); padding: var(--space-5) 0; border-top: var(--border-width) solid var(--color-line-1); text-decoration: none; }
  p { color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  button { padding: var(--space-2) var(--space-4); background: var(--color-surface-1); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); }
  button[aria-disabled='true'] { cursor: wait; opacity: .65; }
</style>
