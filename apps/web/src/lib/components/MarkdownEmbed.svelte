<script lang="ts">
  import { afterNavigate } from '$app/navigation';
  import { markdownEmbedPath, type MarkdownEmbed } from '$lib/markdown-embeds';

  let { embed }: { embed: MarkdownEmbed } = $props();
  let loaded = $state(false);
  let availableWidth = $state(0);
  const canLoad = $derived(embed.provider !== 'youtube' || availableWidth >= 200);
  const label = $derived(embed.provider === 'youtube' ? 'YouTube video' : 'Figma preview');
  const referrerPolicy = $derived(embed.provider === 'youtube' ? 'strict-origin' : 'no-referrer');
  const features = $derived(embed.provider === 'youtube'
    ? 'encrypted-media https://www.youtube-nocookie.com; fullscreen https://www.youtube-nocookie.com; picture-in-picture https://www.youtube-nocookie.com'
    : 'fullscreen https://embed.figma.com https://www.figma.com');

  // A new page or a different URL always needs a new explicit click.
  afterNavigate(() => { loaded = false; });
  $effect(() => {
    if (!canLoad) loaded = false;
  });
</script>

<div class="markdown-embed">
  <div class="content" bind:clientWidth={availableWidth}>
    {#if canLoad}
      <button type="button" aria-expanded={loaded} onclick={() => { loaded = !loaded; }}>
        {loaded ? 'Close' : 'Load'} {label}
      </button>
      {#if loaded}
        <iframe
          src={markdownEmbedPath(embed)}
          title={`Embedded ${label}`}
          sandbox="allow-scripts allow-same-origin"
          referrerpolicy={referrerPolicy}
          allow={features}
          class:figma={embed.provider === 'figma'}
          allowfullscreen
        ></iframe>
      {:else if embed.provider === 'youtube'}
        <span>YouTube receives your IP address and this site’s origin if you load the video.</span>
      {:else}
        <span>Figma receives your IP address if you load the preview.</span>
      {/if}
    {:else}
      <span>There isn’t enough room for the YouTube player here. Use the video link above.</span>
    {/if}
  </div>
</div>

<style>
  .markdown-embed { margin-block: 0 var(--space-4); padding: var(--space-3); box-sizing: border-box; min-width: 0; border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  .content { display: grid; gap: var(--space-2); min-width: 0; }
  button { justify-self: start; padding: var(--space-2) var(--space-3); color: var(--color-ink-1); background: var(--color-surface-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); font: inherit; cursor: pointer; }
  button:hover { border-color: var(--color-signal-1); }
  span { color: var(--color-ink-2); font-size: .9rem; }
  .figma { aspect-ratio: auto; height: min(60vh, 35rem); }
  iframe { border: 0; width: 100%; min-height: 200px; aspect-ratio: 16 / 9; max-height: 75vh; background: var(--color-surface-2); }
</style>
