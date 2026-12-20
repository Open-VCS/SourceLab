<script lang="ts">
  import { resolve } from '$app/paths';

  let _props: { label?: string; iconURL?: string; href?: string } = $props();
  let failedIcon = $state<string>();
</script>

<a class="brand-mark" href={_props.href ?? resolve('/')} aria-label={`${_props.label ?? 'SourceLab'} home`}>
  {#if _props.iconURL && failedIcon !== _props.iconURL}
    <img src={_props.iconURL} alt="" width="24" height="24" onerror={() => { failedIcon = _props.iconURL; }} />
  {:else}
  <img src="/branding/sourcelab.svg" width="32" height="32" alt="" />
  {/if}
  <span>{_props.label ?? 'SourceLab'}</span>
</a>

<style>
  .brand-mark { display: inline-flex; align-items: center; min-width: 0; max-width: min(54vw, 240px); gap: 10px; color: var(--color-ink-1); text-decoration: none; font: 800 20px/1.2 var(--font-ui); letter-spacing: -.055em; }
  img { width: 32px; height: 32px; flex: none; object-fit: contain; border-radius: var(--radius-control); }
  span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  @media(max-width: 440px) {
    .brand-mark { font-size: 17px; gap: 6px; }
    img { width: 26px; height: 26px; }
  }
</style>
