<script lang="ts">
  import { page } from '$app/state';
  import PersonalProfile from '$lib/components/PersonalProfile.svelte';
</script>

{#if page.params.username}
  {#key page.params.username}
    <PersonalProfile username={page.params.username} />
  {/key}
{/if}
