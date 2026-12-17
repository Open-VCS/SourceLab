<script lang="ts">
  let { enabled }: { enabled?: boolean } = $props();
</script>

{#if enabled}<span>{' · Cache enabled'}</span>{/if}
