<script lang="ts">
import { type FileResponse, mediaPreviewUrl, rawFileUrl } from '$lib/api/lore';

let { repoId, file, showDownload = true, deferPreview = false, side, onPlayer, onPlay }: {
  repoId: string;
  file: Pick<FileResponse, 'path' | 'revision' | 'size'>;
  showDownload?: boolean;
  deferPreview?: boolean;
  side?: 'Before' | 'After';
  onPlayer?: (player: HTMLMediaElement | undefined) => void;
  onPlay?: () => void;
} = $props();

const tooLarge = $derived((file.size ?? 0) > 32 * 1024 * 1024);
const isAudio = $derived(/\.wav$/i.test(file.path));
const mediaUrl = $derived(mediaPreviewUrl(repoId, file.path, file.revision));
let opened = $state(false);
const showPlayer = $derived(opened || (!side && !isAudio && !deferPreview));
let failed = $state(false);
let metadata = $state<{ duration: number; dimensions: string }>();

function releasePlayer(player: HTMLMediaElement) {
  return { destroy() {
    // A detached media element can otherwise keep playing or requesting ranges.
    player.pause();
    player.removeAttribute('src');
    player.load();
  } };
}

function readMetadata(player: HTMLMediaElement) {
  if (!side || player.readyState < HTMLMediaElement.HAVE_METADATA) return;
  metadata = {
    duration: player.duration,
    dimensions: player instanceof HTMLVideoElement && player.videoWidth && player.videoHeight
      ? `${player.videoWidth} × ${player.videoHeight} px` : '',
  };
  onPlayer?.(player);
}

function failPlayback() {
  metadata = undefined;
  onPlayer?.(undefined);
  failed = true;
}
</script>

<section class="media-preview" aria-label={side ? `${side} media preview` : 'Media preview'} class:compact={side !== undefined}>
  {#if tooLarge}
    <p>This file exceeds the 32 MiB playback limit. You can still download the original.</p>
  {:else if failed}
    <p role="alert">The preview could not play. The file or its codec may not be supported by this browser.</p>
    <button type="button" onclick={() => { failed = false; }}>Retry playback</button>
  {:else if showPlayer}
    {#if isAudio}
      <!-- biome-ignore lint/a11y/useMediaCaption: SourceLab plays repository assets as committed; no caption source is provided. -->
      <audio use:releasePlayer src={mediaUrl} controls preload="metadata" aria-label={side ? `${side} audio` : 'Audio preview'} onloadedmetadata={(event) => readMetadata(event.currentTarget)} ondurationchange={(event) => readMetadata(event.currentTarget)} onplay={onPlay} onerror={failPlayback}></audio>
    {:else}
      <!-- svelte-ignore a11y_media_has_caption (Repository media plays as committed; SourceLab cannot invent captions.) -->
      <!-- biome-ignore lint/a11y/useMediaCaption: SourceLab plays repository assets as committed; no caption source is provided. -->
      <video use:releasePlayer src={mediaUrl} controls playsinline preload="metadata" aria-label={side ? `${side} video` : 'Video preview'} onloadedmetadata={(event) => readMetadata(event.currentTarget)} ondurationchange={(event) => readMetadata(event.currentTarget)} onplay={onPlay} onerror={failPlayback}></video>
    {/if}
  {:else}
    <button type="button" onclick={() => { opened = true; }}>{side ? `Load ${side.toLowerCase()} ${isAudio ? 'audio' : 'video'}` : `Open ${isAudio ? 'audio' : 'video'} preview`}</button>
  {/if}
  {#if side && showPlayer && !failed && !metadata && !tooLarge}
    <p class="meta" role="status">Loading {side.toLowerCase()} {isAudio ? 'audio' : 'video'}…</p>
  {/if}
  {#if side && metadata}
    <p class="meta">
      {#if Number.isFinite(metadata.duration)}<span>{metadata.duration.toFixed(2)} s</span>{/if}
      {#if metadata.dimensions}<span>{metadata.dimensions}</span>{/if}
    </p>
  {/if}
  {#if showDownload}<a href={rawFileUrl(repoId, file.path, file.revision, true)}>{side ? `Download ${side.toLowerCase()}` : 'Download original'}</a>{/if}
</section>

<style>
  .media-preview {
    display: grid;
    justify-items: start;
    gap: .75rem;
    min-width: 0;
    padding: 1rem;
  }
  button { font: inherit; color: inherit; cursor: pointer; }
  .compact { padding: 0; }
  .compact button {
    min-height: 2.5rem; padding: var(--space-1) var(--space-3); border-radius: var(--radius-control);
    border: var(--border-width) solid var(--color-line-2); color: var(--color-ink-1); background: var(--color-surface-1);
    font: var(--type-caption) var(--font-ui);
  }
  .compact a { color: var(--color-signal-1); font: var(--type-caption) var(--font-ui); }
  .meta { display: flex; flex-wrap: wrap; gap: var(--space-2); color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  audio, video { width: min(100%, 48rem); max-width: 100%; }
  video { max-height: 65vh; background: #000; }
  p { margin: 0; }
</style>
