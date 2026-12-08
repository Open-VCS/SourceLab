<script lang="ts">
  import type { IconName } from './icon';

  let _props: { name: IconName; label?: string } = $props();
</script>

<svg class="icon" viewBox="0 0 24 24" aria-hidden={_props.label ? undefined : 'true'} aria-label={_props.label} role={_props.label ? 'img' : undefined} focusable="false">
  {#if _props.name === 'arrow-right'}
    <path d="M4 12h15M13 6l6 6-6 6" />
  {:else if _props.name === 'arrow-left'}
    <path d="M20 12H5m6 6-6-6 6-6" />
  {:else if _props.name === 'branch'}
    <circle cx="6" cy="5" r="2" /><circle cx="6" cy="19" r="2" /><circle cx="18" cy="7" r="2" />
    <path d="M6 7v10m0 0a10 10 0 0 1 10-10" />
  {:else if _props.name === 'star'}
    <path d="m12 3 2.8 5.7 6.2.9-4.5 4.4 1.1 6.2-5.6-2.9-5.6 2.9 1.1-6.2L3 9.6l6.2-.9Z" />
  {:else if _props.name === 'commit'}
    <path d="M3 12h5m8 0h5" /><circle cx="12" cy="12" r="4" />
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
  {:else if _props.name === 'file-text'}
    <path d="M6 3h8l4 4v14H6zM14 3v5h5M9 13h6M9 17h6" />
  {:else if _props.name === 'folder'}
    <path d="M3 6h7l2 2h9v11H3z" />
  {:else if _props.name === 'home'}
    <path d="m3 11 9-8 9 8M5 10v10h14V10M9 20v-6h6v6" />
  {:else if _props.name === 'panel-left-close' || _props.name === 'panel-left-open'}
    <rect x="3" y="4" width="18" height="16" rx="2" /><path d="M9 4v16" />
    {#if _props.name === 'panel-left-close'}<path d="m16 9-3 3 3 3" />
    {:else}<path d="m13 9 3 3-3 3" />{/if}
  {:else if _props.name === 'chevron-down'}
    <path d="m6 9 6 6 6-6" />
  {:else if _props.name === 'copy'}
    <rect x="9" y="9" width="13" height="13" rx="2" ry="2" /><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1" />
  {:else if _props.name === 'download'}
    <path d="M12 3v13m0 0-4-4m4 4 4-4M4 19h16" />
  {/if}
</svg>

<style>
  .icon { width: 1em; height: 1em; fill: none; stroke: currentColor; stroke-linecap: round; stroke-linejoin: round; stroke-width: 1.8; }
</style>
