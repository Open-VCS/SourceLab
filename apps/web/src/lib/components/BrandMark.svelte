<script lang="ts">
  import { resolve } from '$app/paths';

  let _props: { label?: string } = $props();
</script>

<a class="brand-mark" href={resolve('/')} aria-label={`${_props.label ?? 'SourceLab'} home`}>
  <svg viewBox="0 0 28 28" aria-hidden="true" focusable="false">
    <path d="M4 6h20M4 14h13M4 22h20" />
    <path class="brand-mark__accent" d="M20 10v8" />
  </svg>
  <span>{_props.label ?? 'SourceLab'}</span>
</a>

<style>
  .brand-mark { display: inline-flex; align-items: center; min-width: 0; max-width: min(42vw, 240px); gap: 10px; color: var(--color-ink-1); text-decoration: none; font: 650 var(--type-body) var(--font-ui); letter-spacing: -0.02em; }
  svg { flex: none; width: 24px; height: 24px; fill: none; stroke: currentColor; stroke-linecap: round; stroke-width: 1.7; }
  span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .brand-mark__accent { stroke: var(--color-signal-1); }
</style>
