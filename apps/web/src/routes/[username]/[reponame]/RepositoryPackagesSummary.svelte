<script lang="ts">
  import { fetchRepositoryPackages, type RepositoryPackageList } from '$lib/api/packages';
  import { authState } from '$lib/auth.svelte';

  let { repositoryId, repositoryHref, archived = false }: {
    repositoryId: string;
    repositoryHref: string;
    archived?: boolean;
  } = $props();

  let summary = $state<RepositoryPackageList>();
  const packagesHref = $derived(`${repositoryHref}/packages`);
  const count = new Intl.NumberFormat();
  const heading = $props.id();

  $effect(() => {
    const repoId = repositoryId;
    void authState.user?.id;
    void archived;
    summary = undefined;
    if (authState.status === 'loading') return;
    const request = new AbortController();
    void fetchRepositoryPackages(repoId, { limit: 1, signal: request.signal })
      .then((result) => { if (!request.signal.aborted) summary = result; })
      .catch(() => { /* Retain the link without inventing a count. */ });
    return () => request.abort();
  });
</script>

<section aria-labelledby={heading}>
  <h3 id={heading}>
    <a href={packagesHref}>Packages{#if summary}<span class="count" title="Published package versions">{count.format(summary.total)}</span>{/if}</a>
  </h3>
  {#if summary}
    {@const latest = summary.packages[0]}
    {#if latest}
      <p class="latest">
        <a href={`${packagesHref}?${new URLSearchParams({ id: latest.id })}`}>{latest.name}</a>
        <span class="version">{latest.version}</span>
      </p>
    {:else if summary.total === 0}
      <p>No packages published</p>
    {/if}
    {#if summary.can_publish && !archived}
      <a class="publish" href={`${packagesHref}?new=1`}>Publish a package</a>
    {/if}
  {/if}
</section>

<style>
  section { min-width: 0; padding: var(--space-3) 0; }
  h3 { margin: 0 0 var(--space-1); font: 650 var(--type-meta) var(--font-ui); }
  h3 a { display: inline-flex; gap: var(--space-2); align-items: center; color: var(--color-ink-1); text-decoration: none; }
  a:hover { color: var(--color-signal-1); text-decoration: underline; }
  p { margin: 0; color: var(--color-ink-2); }
  .count { padding: 0 var(--space-2); border-radius: var(--radius-pill); color: var(--color-ink-2); background: var(--color-surface-3); font: var(--type-caption) var(--font-ui); }
  .latest { display: grid; justify-items: start; gap: var(--space-1); overflow-wrap: anywhere; }
  .latest a, .publish { color: var(--color-signal-1); }
  .version { max-width: 100%; font: var(--type-caption) var(--font-mono); color: var(--color-ink-2); }
  .publish { display: inline-block; margin-top: var(--space-2); }
</style>
