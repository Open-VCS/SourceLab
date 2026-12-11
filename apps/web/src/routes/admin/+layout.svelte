<script lang="ts">
  import type { Snippet } from 'svelte';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import InstanceAdminNav from '$lib/components/InstanceAdminNav.svelte';

  let { children }: { children: Snippet } = $props();
  initialiseAuth();
</script>

<div class="admin-layout" class:authorised={authState.isAdmin}>
  {#if authState.isAdmin}
    <aside><InstanceAdminNav /></aside>
  {/if}
  <div class="admin-workspace">
    {@render children()}
  </div>
</div>

<style>
  .admin-layout { min-width: 0; }
  .authorised {
    display: grid; grid-template-columns: 13rem minmax(0, 1fr);
    min-height: min(48rem, 80dvh);
  }
  aside { min-width: 0; border-inline-end: 1px solid var(--color-line-1); background: var(--color-surface-1); }
  .admin-workspace { min-width: 0; }
  @media (max-width: 760px) {
    .authorised { grid-template-columns: minmax(0, 1fr); grid-template-rows: auto 1fr; min-height: 0; }
    aside { border-inline-end: 0; border-block-end: 1px solid var(--color-line-1); }
  }
</style>
