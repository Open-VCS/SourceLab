<script lang="ts">
  import type { IconName } from './icon';

  let _props: { name: IconName; label?: string } = $props();
</script>

<svg class="icon" viewBox="0 0 24 24" aria-hidden={_props.label ? undefined : 'true'} aria-label={_props.label} role={_props.label ? 'img' : undefined} focusable="false">
  {#if _props.name === 'arrow-right'}
    <path d="M4 12h15M13 6l6 6-6 6" />
  {:else if _props.name === 'check'}
    <path d="m5 12 4 4L19 6" />
  {:else if _props.name === 'close'}
    <path d="m6 6 12 12M18 6 6 18" />
  {:else if _props.name === 'plus'}
    <path d="M12 5v14M5 12h14" />
  {:else if _props.name === 'search'}
    <circle cx="10.5" cy="10.5" r="5.5" /><path d="m15 15 4 4" />
  {:else if _props.name === 'settings'}
    <path d="M12 8a4 4 0 1 0 0 8 4 4 0 0 0 0-8Zm0-5v2m0 14v2M4.93 4.93l1.41 1.41m11.32 11.32 1.41 1.41M3 12h2m14 0h2M4.93 19.07l1.41-1.41M17.66 6.34l1.41-1.41" />
  {/if}
</svg>

<style>
  .icon { width: 1em; height: 1em; fill: none; stroke: currentColor; stroke-linecap: round; stroke-linejoin: round; stroke-width: 1.8; }
</style>
