<script lang="ts">
  import type { Snippet } from 'svelte';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import InstanceAdminNav from '$lib/components/InstanceAdminNav.svelte';

  let { children }: { children: Snippet } = $props();
  initialiseAuth();
  let collapsed = $state(false);
</script>

<div class="admin-layout" class:studio={authState.isAdmin} class:authorised={authState.isAdmin}>
  {#if authState.isAdmin}
    <aside class:collapsed><InstanceAdminNav bind:collapsed /></aside>
  {/if}
  <div class="admin-workspace" class:studio-content={authState.isAdmin}>
    {@render children()}
  </div>
</div>

<style>
  .admin-layout { min-width: 0; min-height: 0; }
  .authorised {
    width: 100%;
  }
  aside { min-width: 0; }
  @media (min-width:761px) { .authorised > aside { align-self:stretch; position:relative; } }
  .admin-workspace { min-width: 0; }
  @media (max-width: 760px) {
    .authorised { display:grid; grid-template-columns: minmax(0, 1fr); grid-template-rows: auto 1fr; }
    aside { border-inline-end: 0; border-block-end: var(--border-width) solid var(--color-line-1); }
  }
</style>
