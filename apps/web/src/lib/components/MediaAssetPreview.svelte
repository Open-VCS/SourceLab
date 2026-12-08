<script lang="ts">
import { type FileResponse, rawFileUrl } from '$lib/api/lore';

let { repoId, file, showDownload = true }: {
  repoId: string;
  file: Pick<FileResponse, 'path' | 'revision' | 'size'>;
  showDownload?: boolean;
} = $props();

const tooLarge = $derived((file.size ?? 0) > 32 * 1024 * 1024);
const isAudio = $derived(/\.wav$/i.test(file.path));
const mediaUrl = $derived(
  `/api/v1/repos/${encodeURIComponent(repoId)}/media-preview?${new URLSearchParams({ path: file.path, revision: file.revision })}`,
);
let opened = $state(false);
let failed = $state(false);
</script>

<section class="media-preview" aria-label="Media preview">
  {#if tooLarge}
    <p>This file exceeds the 32 MiB playback limit. You can still download the original.</p>
  {:else if failed}
    <p role="alert">The preview could not play. The file or its codec may not be supported by this browser.</p>
    <button type="button" onclick={() => { failed = false; }}>Retry playback</button>
  {:else if opened}
    {#if isAudio}
      <!-- biome-ignore lint/a11y/useMediaCaption: SourceLab plays repository assets as committed; no caption source is provided. -->
      <audio src={mediaUrl} controls preload="metadata" aria-label="Audio preview" onerror={() => { failed = true; }}></audio>
    {:else}
      <!-- svelte-ignore a11y_media_has_caption (Repository media plays as committed; SourceLab cannot invent captions.) -->
      <!-- biome-ignore lint/a11y/useMediaCaption: SourceLab plays repository assets as committed; no caption source is provided. -->
      <video src={mediaUrl} controls playsinline preload="metadata" aria-label="Video preview" onerror={() => { failed = true; }}></video>
    {/if}
  {:else}
    <button type="button" onclick={() => { opened = true; }}>Open {isAudio ? 'audio' : 'video'} preview</button>
  {/if}
  {#if showDownload}<a href={rawFileUrl(repoId, file.path, file.revision, true)}>Download original</a>{/if}
</section>

<style>
  .media-preview {
    display: grid;
    justify-items: start;
    gap: .75rem;
    min-width: 0;
    padding: 1rem;
  }
  audio, video { width: min(100%, 48rem); max-width: 100%; }
  video { max-height: 65vh; background: #000; }
  p { margin: 0; }
  button { font: inherit; color: inherit; cursor: pointer; }
</style>
