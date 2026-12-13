<script lang="ts">
  import { publicRepositories, type Repository } from '$lib/api/repos';
  import { repositoryPath } from '$lib/dashboard/format';
  import { instanceInfo } from '$lib/instance-info.svelte';
  import Icon from './Icon.svelte';

  let query = $state('');
  let offset = $state(0);
  let rows = $state<Repository[]>([]);
  let loading = $state(true);
  let failed = $state(false);
  $effect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    const search = query.trim();
    const start = offset;
    loading = true;
    const timer = setTimeout(async () => {
      try {
        const results = await publicRepositories(search, start, signal);
        if (!signal.aborted) { rows = results; failed = false; }
      } catch {
        if (!signal.aborted) failed = true;
      } finally {
        if (!signal.aborted) loading = false;
      }
    }, search ? 200 : 0);
    return () => { clearTimeout(timer); controller.abort(); };
  });
</script>
<section>
  <small>{instanceInfo.name}</small>
  <h1>Public repositories</h1>
  <input type="search" maxlength="100" aria-label="Search public repositories" placeholder="Find a repository…" bind:value={query} oninput={() => offset = 0} />
  {#if loading}<p role="status">Loading repositories…</p>
  {:else if failed}<p role="alert">Could not load repositories. <a href="/sign-in">Sign in</a></p>
  {:else}
    {#each rows.slice(0,20) as repo (repo.id)}
      <a class="entry" href={repositoryPath(repo)}><Icon name="folder" />
        <div><strong>{repo.owner} / {repo.slug}</strong>{repo.archived ? ' · Archived' : ''}
          {#if repo.description}<p>{repo.description}</p>{/if}
        </div>
      </a>
    {:else}<p role="status">{query ? 'No matching repositories.' : 'No public repositories available.'}</p>{/each}
    {#if offset > 0}<button type="button" onclick={() => offset -= 20}>Previous</button>{/if}
    {#if rows.length > 20 && offset < 500}<button type="button" onclick={() => offset += 20}>Next</button>
    {:else if rows.length > 20}<p>Refine your search to see more results.</p>{/if}
  {/if}
</section>
<style>
  section { width: min(940px,100% - 40px); margin: var(--space-12) auto; overflow-wrap: anywhere; }
  small, .entry:hover { color: var(--color-signal-1); }
  h1 { margin: var(--space-2) 0 var(--space-6); }
  input { width: 100%; margin-bottom: var(--space-5); }
  .entry { display: flex; gap: var(--space-3); padding: var(--space-5) 0; border-top: var(--border-width) solid var(--color-line-1); text-decoration: none; }
  p { color: var(--color-ink-2); font: var(--type-body) var(--font-ui); }
  button { padding: var(--space-2) var(--space-4); background: var(--color-surface-1); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); }
</style>
