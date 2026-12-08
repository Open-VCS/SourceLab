<script lang="ts">
  import { repositoryIconURL } from '$lib/api/repository-icon';

  let { slug, repositoryId, version }: { slug: string; repositoryId?: string; version?: string } = $props();
  const source = $derived(repositoryId && version ? repositoryIconURL(repositoryId, version) : undefined);
  let failed = $state<string>();
</script>

{#if source && source !== failed}
  {#key source}
    <img src={source} alt="" onerror={() => { failed = source; }} />
  {/key}
{:else}
  {slug.slice(0, 2).toUpperCase()}
{/if}

<style>
  img { width: 100%; height: 100%; min-width: 0; min-height: 0; display: block; object-fit: contain; border-radius: inherit; }
</style>
