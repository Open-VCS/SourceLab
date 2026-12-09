<script lang="ts">
  import type { UnrealThumbnail } from '$lib/api/unreal-preview';

  let { name, thumbnail, bytes }: { name: string; thumbnail?: UnrealThumbnail; bytes?: ArrayBuffer } = $props();
  let thumbnailUrl = $state<string>();
  let imageError = $state(false);
  $effect(() => {
    imageError = false;
    thumbnailUrl = undefined;
    if (!bytes || !thumbnail) return;
    const url = URL.createObjectURL(new Blob([bytes], { type: thumbnail.mime }));
    thumbnailUrl = url;
    return () => URL.revokeObjectURL(url);
  });
</script>

{#if thumbnailUrl && thumbnail && !imageError}
    <figure>
      <img src={thumbnailUrl} alt={`Saved thumbnail of ${name}`} width={thumbnail.width} height={thumbnail.height} onerror={() => { imageError = true; }} />
      <figcaption>Saved editor thumbnail · {thumbnail.width} × {thumbnail.height}</figcaption>
    </figure>
  {:else}
    <p>No supported editor thumbnail is embedded in this revision.</p>
  {/if}
<style>
  figure, p { margin: 0; }
  img { display: block; max-width: 100%; height: auto; border-radius: var(--radius-control); }
  figcaption { margin-top: var(--space-2); }
  figcaption, p { color: var(--color-ink-2); }
</style>
