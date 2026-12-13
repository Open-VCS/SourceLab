<script lang="ts">
  import type { RasterSides } from '$lib/repositories/asset-comparison';

  type Size = { width: number; height: number };
  type Pane = Size | 'error' | undefined;
  let { images }: { images: RasterSides } = $props();
  let expanded = $state(false);
  let mode = $state<'side' | 'overlay'>('side');
  let amount = $state(50);
  let beforeSize = $state<Pane>();
  let afterSize = $state<Pane>();
  let retryId = $state(0);

  const loaded = (size: Pane): size is Size => typeof size === 'object';
  const paired = $derived(Boolean(images.before && images.after));
  const ready = $derived(loaded(beforeSize) && loaded(afterSize));
  const width = $derived(Math.max(loaded(beforeSize) ? beforeSize.width : 1, loaded(afterSize) ? afterSize.width : 1));
  const height = $derived(Math.max(loaded(beforeSize) ? beforeSize.height : 1, loaded(afterSize) ? afterSize.height : 1));
  const overlay = $derived(mode === 'overlay' && ready);
  const failed = $derived(beforeSize === 'error' || afterSize === 'error');

  function retry() {
    beforeSize = undefined;
    afterSize = undefined;
    amount = 50;
    mode = 'side';
    retryId++;
  }

  function dimensions(image: EventTarget | null): Pane {
    return image instanceof HTMLImageElement && image.naturalWidth && image.naturalHeight
      ? { width: image.naturalWidth, height: image.naturalHeight }
      : 'error';
  }
</script>

<div class="asset-compare">
  <button type="button" class="toggle" aria-expanded={expanded} onclick={() => {
    expanded = !expanded;
    if (expanded) retry();
  }}>{expanded ? 'Hide image preview' : paired ? 'Compare image' : 'Preview image'}</button>
  {#if expanded}
    <section aria-label="Image comparison">
      {#if paired}
        <fieldset class="asset-controls" aria-label="Image comparison mode">
          <button type="button" aria-pressed={mode === 'side'} disabled={!ready} onclick={() => { mode = 'side'; }}>Side by side</button>
          <button type="button" aria-pressed={mode === 'overlay'} disabled={!ready} onclick={() => { mode = 'overlay'; }}>Overlay slider</button>
        </fieldset>
      {/if}
      {#if failed}
        <button type="button" onclick={retry}>Reload image preview</button>
      {/if}
      <div class="asset-meta" class:paired>
        {#if images.before}
          <div><strong>Before</strong> <code>{images.before.revision.slice(0, 12)}</code>
            {#if loaded(beforeSize)} <span>{beforeSize.width} × {beforeSize.height} px</span>{/if}
            {#if !beforeSize}<span role="status">Loading before image…</span>{/if}
            {#if beforeSize === 'error'}<span role="alert">Before image unavailable or too large to preview.</span>{/if}
          </div>
        {/if}
        {#if images.after}
          <div><strong>After</strong> <code>{images.after.revision.slice(0, 12)}</code>
            {#if loaded(afterSize)} <span>{afterSize.width} × {afterSize.height} px</span>{/if}
            {#if !afterSize}<span role="status">Loading after image…</span>{/if}
            {#if afterSize === 'error'}<span role="alert">After image unavailable or too large to preview.</span>{/if}
          </div>
        {/if}
      </div>
      {#key retryId}
        <div class="asset-images" class:paired class:overlay
          style:--canvas-ratio={width / height} style:--reveal={`${amount}%`}>
          {#if images.before}
            <div class="asset-pane">
              <img src={images.before.src} alt={`Before: ${images.before.path}`}
                class:invisible={!loaded(beforeSize)}
                style:--pane-width={loaded(beforeSize) ? `${100 * beforeSize.width / width}%` : '100%'}
                style:--pane-height={loaded(beforeSize) ? `${100 * beforeSize.height / height}%` : '100%'}
                onload={(event) => { beforeSize = dimensions(event.currentTarget); }}
                onerror={() => { beforeSize = 'error'; }} />
            </div>
          {/if}
          {#if images.after}
            <div class="asset-pane after">
              <img src={images.after.src} alt={`After: ${images.after.path}`}
                class:invisible={!loaded(afterSize)}
                style:--pane-width={loaded(afterSize) ? `${100 * afterSize.width / width}%` : '100%'}
                style:--pane-height={loaded(afterSize) ? `${100 * afterSize.height / height}%` : '100%'}
                onload={(event) => { afterSize = dimensions(event.currentTarget); }}
                onerror={() => { afterSize = 'error'; }} />
            </div>
          {/if}
          {#if overlay}<span class="divider" aria-hidden="true"></span>{/if}
        </div>
      {/key}
      {#if overlay}
        <label class="slider">Reveal after image <span>{amount}%</span>
          <input type="range" min="0" max="100" step="1" bind:value={amount} aria-label="Reveal after image" />
        </label>
        <p>Images are centered at the same pixel scale.</p>
      {/if}
    </section>
  {/if}
</div>

<style>
  .asset-compare, section { display: grid; gap: var(--space-3); min-width: 0; padding: var(--space-3); }
  section { padding: 0; }
  button {
    justify-self: start; min-height: 2.5rem; padding: var(--space-1) var(--space-3); border-radius: var(--radius-control);
    border: var(--border-width) solid var(--color-line-2); color: var(--color-ink-1); background: var(--color-surface-1); font: var(--type-caption) var(--font-ui);
  }
  button[aria-pressed="true"] { background: var(--color-surface-selected); border-color: var(--color-signal-1); }
  .asset-controls { border: 0; padding: 0; margin: 0; min-width: 0; display: flex; flex-wrap: wrap; gap: var(--space-2); }
  .asset-meta, .asset-images { display: grid; gap: var(--space-2); min-width: 0; }
  .asset-meta.paired, .asset-images.paired:not(.overlay) { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .asset-meta > div { display: flex; gap: var(--space-2); flex-wrap: wrap; align-items: center; overflow-wrap: anywhere; color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  .asset-meta [role="alert"] { color: var(--color-status-error); }
  .asset-pane, .asset-images.overlay, .overlay .asset-pane.after {
    background: repeating-conic-gradient(var(--color-surface-2) 0 25%, var(--color-surface-3) 0 50%) 0 / 20px 20px;
  }
  .asset-pane {
    min-width: 0; min-height: 5rem; display: grid; place-items: center; border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control);
  }
  .asset-pane img { display: block; max-width: 100%; max-height: 55vh; object-fit: contain; }
  .invisible { visibility: hidden; }
  .asset-images.overlay {
    position: relative; justify-self: center; overflow: hidden; aspect-ratio: var(--canvas-ratio);
    width: min(100%, calc(55vh * var(--canvas-ratio))); border-radius: var(--radius-control);
  }
  .overlay .asset-pane { position: absolute; inset: 0; min-height: 0; border: 0; background: transparent; }
  .overlay img { width: var(--pane-width); height: var(--pane-height); }
  .overlay .asset-pane.after { clip-path: inset(0 calc(100% - var(--reveal)) 0 0); }
  .divider { position: absolute; inset: 0 auto 0 var(--reveal); border-left: 2px solid var(--color-signal-1); pointer-events: none; }
  .slider { display: grid; grid-template-columns: 1fr auto; align-items: center; gap: var(--space-2); color: var(--color-ink-1); font: var(--type-caption) var(--font-ui); }
  input { grid-column: 1 / -1; width: 100%; min-height: 2rem; margin: 0; accent-color: var(--color-signal-1); }
  p { margin: 0; color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
</style>
