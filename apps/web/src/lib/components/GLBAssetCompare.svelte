<script lang="ts">
  import type { PinnedAssetSide, PinnedAssetSides } from '$lib/repositories/asset-comparison';
  import type { GeometryView, Viewpoint } from '$lib/repositories/glb-comparison';
  import GLBPreview from './GLBPreview.svelte';

  let { geometry, expanded, onToggle }: { geometry: PinnedAssetSides; expanded: boolean; onToggle: () => void } = $props();
  let before = $state.raw<GeometryView>();
  let after = $state.raw<GeometryView>();
  let beforePosition = $state.raw<Viewpoint>();
  let afterPosition = $state.raw<Viewpoint>();
  let announcement = $state('');
  const paired = $derived(Boolean(geometry.before && geometry.after));
  const format = new Intl.NumberFormat(undefined, { maximumSignificantDigits: 6 });

  $effect(() => {
    if (!expanded) {
      before = undefined;
      after = undefined;
      beforePosition = undefined;
      afterPosition = undefined;
      announcement = '';
    }
  });

  function match(source: Viewpoint | undefined, target: GeometryView | undefined, label: string) {
    if (!source || !target) return;
    target.setViewpoint(source);
    announcement = `${label} viewpoint matched.`;
  }
</script>

{#snippet pane(side: 'Before' | 'After', file: PinnedAssetSide, view: GeometryView | undefined, onView: (view: GeometryView | undefined) => void, onViewpoint: (position: Viewpoint | undefined) => void)}
  <div class="pane">
    <header><strong>{side}</strong> <code title={file.revision}>{file.revision.slice(0, 12)}</code> <span title={file.path}>{file.path}</span></header>
    <GLBPreview repoId={geometry.repoId} {file} {side} {onView} {onViewpoint} />
    {#if view}
      <dl>
        <div><dt>Triangles</dt><dd>{format.format(view.facts.triangles)}</dd></div>
        <div><dt>Vertices</dt><dd>{format.format(view.facts.vertices)}</dd></div>
        <div><dt>Model bounds</dt><dd>{view.facts.bounds.map((length) => format.format(length)).join(' × ')}</dd></div>
      </dl>
    {/if}
  </div>
{/snippet}

<div class="asset-compare">
  <button type="button" aria-expanded={expanded} onclick={onToggle}>
    {expanded ? 'Hide 3D comparison' : paired ? 'Compare 3D geometry' : 'Preview 3D geometry'}
  </button>
  {#if expanded}
    <section aria-label="3D geometry comparison">
      <p>Each view is centered and scaled independently. Model bounds show the original dimensions.</p>
      <div class="panes" class:paired>
        {#if geometry.before}{@render pane('Before', geometry.before, before, (view) => { before = view; }, (position) => { beforePosition = position; })}{/if}
        {#if geometry.after}{@render pane('After', geometry.after, after, (view) => { after = view; }, (position) => { afterPosition = position; })}{/if}
      </div>
      {#if before && after && beforePosition && afterPosition}
        <div class="actions">
          <button type="button" onclick={() => match(beforePosition, after, 'After')}>Match After to Before viewpoint</button>
          <button type="button" onclick={() => match(afterPosition, before, 'Before')}>Match Before to After viewpoint</button>
        </div>
      {/if}
      <p role="status">{announcement}</p>
    </section>
  {/if}
</div>

<style>
  .asset-compare, section, .panes { display: grid; gap: var(--space-3); min-width: 0; }
  .asset-compare { padding: var(--space-3); }
  @media (min-width: 850px) { .panes.paired { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
  .pane { min-width: 0; padding: var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); }
  header, .actions, dl { display: flex; gap: var(--space-2); flex-wrap: wrap; align-items: center; overflow-wrap: anywhere; }
  header { margin-bottom: var(--space-2); }
  header, p, dl { color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  header strong, dt { color: var(--color-ink-1); }
  dl { gap: var(--space-4); margin: var(--space-3) 0 0; }
  dd { margin: 0; font-family: var(--font-mono); }
  button {
    justify-self: start; min-height: 2.5rem; padding: var(--space-1) var(--space-3); border-radius: var(--radius-control);
    border: var(--border-width) solid var(--color-line-2); color: var(--color-ink-1); background: var(--color-surface-1); font: var(--type-caption) var(--font-ui); cursor: pointer;
  }
  p { margin: 0; }
  p:empty { display: none; }
</style>
