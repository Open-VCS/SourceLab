<script lang="ts">
  import type { MediaSides, PinnedAssetSide } from '$lib/repositories/asset-comparison';
  import MediaAssetPreview from './MediaAssetPreview.svelte';

  let { media }: { media: MediaSides } = $props();
  let expanded = $state(false);
  let before = $state<HTMLMediaElement>();
  let after = $state<HTMLMediaElement>();
  let positionMessage = $state('');
  const paired = $derived(Boolean(media.before && media.after));

  function toggle() {
    if (expanded) {
      before?.pause();
      after?.pause();
      before = undefined;
      after = undefined;
      positionMessage = '';
    }
    expanded = !expanded;
  }

  function matchTime(source: HTMLMediaElement | undefined, target: HTMLMediaElement | undefined, label: string) {
    if (!source || !target || !Number.isFinite(target.duration)) return;
    source.pause();
    target.pause();
    const matched = Math.min(source.currentTime, target.duration);
    target.currentTime = matched;
    positionMessage = matched < source.currentTime
      ? `${label} ends at ${matched.toFixed(2)} seconds.`
      : `${label} moved to ${matched.toFixed(2)} seconds.`;
  }
</script>

{#snippet pane(side: 'Before' | 'After', file: PinnedAssetSide, onPlayer: (player: HTMLMediaElement | undefined) => void, onPlay: () => void)}
  <div class="pane">
    <header><strong>{side}</strong> <code title={file.revision}>{file.revision.slice(0, 12)}</code> <span title={file.path}>{file.path}</span></header>
    <MediaAssetPreview repoId={media.repoId} {file} {side} {onPlayer} {onPlay} />
  </div>
{/snippet}

<div class="asset-compare">
  <button type="button" aria-expanded={expanded} onclick={toggle}>
    {expanded ? 'Hide media comparison' : paired ? 'Compare media' : 'Preview media'}
  </button>
  {#if expanded}
    <section aria-label="Media comparison">
      <div class="panes" class:paired>
        {#if media.before}{@render pane('Before', media.before, (player) => { before = player; positionMessage = ''; }, () => after?.pause())}{/if}
        {#if media.after}{@render pane('After', media.after, (player) => { after = player; positionMessage = ''; }, () => before?.pause())}{/if}
      </div>
      {#if before && after && Number.isFinite(before.duration) && Number.isFinite(after.duration)}
        <div class="positions">
          <button type="button" onclick={() => matchTime(before, after, 'After')}>Match Before time in After</button>
          <button type="button" onclick={() => matchTime(after, before, 'Before')}>Match After time in Before</button>
        </div>
      {/if}
      <p role="status">{positionMessage}</p>
    </section>
  {/if}
</div>

<style>
  .asset-compare, section { display: grid; gap: var(--space-3); min-width: 0; }
  .asset-compare { padding: var(--space-3); }
  .panes { display: grid; gap: var(--space-3); min-width: 0; }
  @media (min-width: 850px) { .panes.paired { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
  .pane { min-width: 0; padding: var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); }
  header { display: flex; gap: var(--space-2); flex-wrap: wrap; align-items: center; margin-bottom: var(--space-2); overflow-wrap: anywhere; }
  header, p { color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  header strong { color: var(--color-ink-1); }
  button {
    justify-self: start; min-height: 2.5rem; padding: var(--space-1) var(--space-3); border-radius: var(--radius-control);
    border: var(--border-width) solid var(--color-line-2); color: var(--color-ink-1); background: var(--color-surface-1); font: var(--type-caption) var(--font-ui); cursor: pointer;
  }
  .positions { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  p { margin: 0; }
  p:empty { display: none; }
</style>
