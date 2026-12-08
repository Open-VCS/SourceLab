<script lang="ts">
  import { fetchRepositoryReleases, type RepositoryReleaseList } from '$lib/api/releases';
  import { authState } from '$lib/auth.svelte';

  let { repositoryId, repositoryHref, archived = false }: {
    repositoryId: string;
    repositoryHref: string;
    archived?: boolean;
  } = $props();

  let summary = $state<RepositoryReleaseList>();
  const releasesHref = $derived(`${repositoryHref}/releases`);
  const count = new Intl.NumberFormat();
  const heading = $props.id();

  $effect(() => {
    const repoId = repositoryId;
    void authState.user?.id;
    void archived;
    summary = undefined;
    if (authState.status === 'loading') return;
    const request = new AbortController();
    void fetchRepositoryReleases(repoId, { limit: 1, signal: request.signal })
      .then((result) => {
        if (!request.signal.aborted) summary = result;
      })
      .catch(() => { /* Retain the link; do not imply an unavailable count is zero. */ });
    return () => request.abort();
  });
</script>

<section aria-labelledby={heading}>
  <h3 id={heading}>
    <a href={releasesHref}>
      Releases{#if summary}<span class="count">{count.format(summary.total)}</span>{/if}
    </a>
  </h3>
  {#if summary}
    {@const latest = summary.releases[0]}
    {#if latest}
      <p class="latest">
        <span class="version">{latest.version}</span>
        <a href={`${releasesHref}?${new URLSearchParams({ id: latest.id })}`}>{latest.title}</a>
      </p>
    {:else if summary.total === 0}
      <p>No releases published</p>
    {/if}
    {#if summary.can_publish && !archived}
      <a class="create" href={`${releasesHref}?new=1`}>Create a new release</a>
    {/if}
  {/if}
</section>

<style>
  section { min-width: 0; padding: var(--space-3) 0; }
  h3 { margin: 0 0 var(--space-1); font: 650 var(--type-meta) var(--font-ui); }
  h3 a { display: inline-flex; gap: var(--space-2); align-items: center; color: var(--color-ink-1); text-decoration: none; }
  h3 a:hover, a:hover { color: var(--color-signal-1); text-decoration: underline; }
  p { margin: 0; color: var(--color-ink-2); }
  .count { padding: 0 var(--space-2); border-radius: var(--radius-pill); color: var(--color-ink-2); background: var(--color-surface-3); font: var(--type-caption) var(--font-ui); }
  .latest { display: grid; justify-items: start; gap: var(--space-1); overflow-wrap: anywhere; }
  .latest a, .create { color: var(--color-signal-1); }
  .version { max-width: 100%; font: var(--type-caption) var(--font-mono); color: var(--color-ink-2); }
  .create { display: inline-block; margin-top: var(--space-2); }
</style>
