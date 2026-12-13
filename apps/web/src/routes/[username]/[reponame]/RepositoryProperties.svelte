<script lang="ts">
  import { fetchRepositoryProperties, type RepositoryProperty } from '$lib/api/custom-properties';

  let { repoId, repositoryHref, canEdit = false }: {
    repoId: string;
    repositoryHref: string;
    canEdit?: boolean;
  } = $props();

  let properties = $state<RepositoryProperty[]>();
  const settingsHref = $derived(`${repositoryHref}/settings/custom-properties`);

  $effect(() => {
    const id = repoId;
    const request = new AbortController();
    properties = undefined;
    void fetchRepositoryProperties(id, request.signal).then((snapshot) => {
      if (!request.signal.aborted) properties = snapshot.properties;
    }).catch(() => { /* Don't display unknown metadata as empty. */ });
    return () => { request.abort(); };
  });
</script>

{#if properties?.length}
  <section aria-labelledby="repository-properties-title">
    <div class="title">
      <h3 id="repository-properties-title">Custom properties</h3>
      {#if canEdit}<a href={settingsHref}>Edit</a>{/if}
    </div>
    <dl>
      {#each properties as property (property.name)}
        <div>
          <dt>{property.name}</dt>
          <dd>{property.value === '' ? 'Empty text' : String(property.value)}</dd>
        </div>
      {/each}
    </dl>
  </section>
{:else if canEdit && properties}
  <a class="add" href={settingsHref}>Add custom properties</a>
{/if}

<style>
  section { min-width: 0; padding-bottom: var(--space-3); border-bottom: var(--border-width) solid var(--repo-border); }
  .title { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: var(--space-1); }
  h3 { margin: 0; color: var(--color-ink-1); font: 680 var(--type-body) var(--font-ui); }
  a { color: var(--color-signal-1); }
  dl { display: grid; gap: var(--space-2); margin: var(--space-2) 0 0; }
  dt { color: var(--color-ink-3); font-weight: 600; font-size: var(--type-caption); }
  dd { margin: 0; color: var(--color-ink-1); }
  dl > div { min-width: 0; overflow-wrap: anywhere; }
  .add { display: inline-block; width: fit-content; padding-block: var(--space-1); }
</style>
