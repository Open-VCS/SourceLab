<script lang="ts">
  import type { UnrealTexture } from '$lib/api/unreal-preview';
  import UnrealSavedThumbnail from './UnrealSavedThumbnail.svelte';

  let { texture, bytes }: { texture: UnrealTexture; bytes?: ArrayBuffer } = $props();
</script>

<section class="texture" aria-label="Texture preview">
  <h5>Texture2D · {texture.name}</h5>
  <UnrealSavedThumbnail name={texture.name} thumbnail={texture.thumbnail} {bytes} />
  {#if texture.sourceSize || texture.sourceFormat || texture.pixelFormat || texture.compressionSettings || texture.sourceCompression || texture.srgb !== undefined}
    <dl>
      {#if texture.sourceSize}<dt>Source dimensions</dt><dd>{texture.sourceSize.width} × {texture.sourceSize.height}</dd>{/if}
      {#if texture.sourceFormat}<dt>Source format</dt><dd>{texture.sourceFormat}</dd>{/if}
      {#if texture.pixelFormat}<dt>Pixel format</dt><dd>{texture.pixelFormat}</dd>{/if}
      {#if texture.compressionSettings}<dt>Compression setting</dt><dd>{texture.compressionSettings}</dd>{/if}
      {#if texture.sourceCompression}<dt>Source compression</dt><dd>{texture.sourceCompression}</dd>{/if}
      {#if texture.srgb !== undefined}<dt>sRGB</dt><dd>{texture.srgb ? 'Yes' : 'No'}</dd>{/if}
    </dl>
  {/if}
</section>

<style>
  .texture { display: grid; gap: var(--space-3); padding: var(--space-3); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); min-width: 0; }
  h5, dl, dd { margin: 0; }
  dd { color: var(--color-ink-2); }
  dl { display: grid; grid-template-columns: minmax(0, max-content) minmax(0, 1fr); gap: var(--space-2); }
</style>
