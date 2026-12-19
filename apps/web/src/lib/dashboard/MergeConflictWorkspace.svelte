<script lang="ts">
  import { untrack } from 'svelte';
  import type { ConflictPreview } from '$lib/api/pull-conflicts';
  import type { Draft, Side } from './conflict-draft';
  import MergeCodePane from './MergeCodePane.svelte';
  import { lineHeight, linkedLine, paneFor, ribbonPath, type Ranges } from './merge-pane';

  let { file, draft, source, target, ranges, locked, select, navigate }: {
    file: ConflictPreview['files'][number]; draft: Draft; source: string; target: string;
    ranges: Ranges; locked: boolean; select: (index: number, side: Side) => void; navigate: (index: number) => void;
  } = $props();
  const sourceView = $derived(paneFor(file.source, ranges, 'source'));
  const targetView = $derived(paneFor(file.target, ranges, 'target'));
  let sourcePane = $state<MergeCodePane>();
  let targetPane = $state<MergeCodePane>();
  let sourceTop = $state(0);
  let targetTop = $state(0);
  let height = $state(320);
  let linked = $state(true);
  $effect(() => {
    const index = draft.current;
    const a = sourcePane, b = targetPane;
    if (a && b) untrack(() => { a.reveal(index); b.reveal(index); });
  });

  function move(side: Side, top: number, user: boolean) {
    if (side === 'source') {
      sourceTop = top;
      if (user && linked) targetPane?.scrollToPixel(linkedLine(sourceView, targetView, top / lineHeight) * lineHeight);
    } else {
      targetTop = top;
      if (user && linked) sourcePane?.scrollToPixel(linkedLine(targetView, sourceView, top / lineHeight) * lineHeight);
    }
  }
  const ribbons = $derived(sourceView.blocks.flatMap((l, i) => {
    const r = targetView.blocks[i];
    if (!r || r.hunk !== l.hunk) return [];
    const a = l.top * lineHeight - sourceTop, b = l.end * lineHeight - sourceTop;
    const c = r.top * lineHeight - targetTop, d = r.end * lineHeight - targetTop;
    if (Math.max(b,d) <= 0 || Math.min(a,c) >= height) return [];
    return [{ id: l.hunk, path: ribbonPath(a,b,c,d), a, c, added:l.added }];
  }));
</script>

<div class="legend">
  <span>Select a highlighted block to accept its side.</span>
  <label><input type="checkbox" bind:checked={linked} /> Link scrolling</label>
</div>
<fieldset class="workspace" aria-label="Merge workspace" style:--line-height={`${lineHeight}px`}>
  <MergeCodePane bind:this={sourcePane} pane={sourceView} path={file.path} side="source" branch={source} {draft} {locked} {select} onMove={(top, user) => move('source', top, user)} />
  <div class="link-column">
    <div class="separator-head"></div>
    <div class="links" bind:clientHeight={height}>
      <svg viewBox={`0 0 60 ${height || 1}`} preserveAspectRatio="none" aria-hidden="true">
        {#each ribbons as link (link.id)}
          <path data-hunk={link.id} d={link.path} class:active={draft.current === link.id} class:added={link.added} />
        {/each}
      </svg>
      {#each ribbons as link (link.id)}
        {#if link.a >= 0 && link.a < height - 14}<button type="button" class="arrow source" style:top={`${link.a}px`} title="Accept source" aria-label={`Use source block ${link.id + 1}`} disabled={locked || draft.manual !== null} onclick={() => select(link.id, 'source')}>›</button>{/if}
        {#if link.c >= 0 && link.c < height - 14}<button type="button" class="arrow target" style:top={`${link.c}px`} title="Accept target" aria-label={`Use target block ${link.id + 1}`} disabled={locked || draft.manual !== null} onclick={() => select(link.id, 'target')}>‹</button>{/if}
      {/each}
    </div>
  </div>
  <MergeCodePane bind:this={targetPane} pane={targetView} path={file.path} side="target" branch={target} {draft} {locked} {select} onMove={(top, user) => move('target', top, user)} />
  <nav class="overview" aria-label="Conflict overview">
    {#each sourceView.blocks as block (block.hunk)}
      <button type="button" class:active={draft.current === block.hunk} class:complete={Boolean(draft.choices[block.hunk])}
        title={`Go to conflict ${block.hunk + 1}`} aria-label={`Go to conflict ${block.hunk + 1}`}
        aria-current={draft.current === block.hunk ? 'true' : undefined}
        style:top={`clamp(0px,${100 * block.top / Math.max(sourceView.height, 1)}%,calc(100% - 8px))`}
        onclick={() => { navigate(block.hunk); sourcePane?.reveal(block.hunk); targetPane?.reveal(block.hunk); }}></button>
    {/each}
  </nav>
</fieldset>
<p class="picked" role="status">{draft.manual !== null ? 'Manual result in use.' : draft.choices[draft.current] ? `Accepted ${draft.choices[draft.current]} for conflict ${draft.current + 1}.` : 'No side selected for this conflict.'}</p>

<style>
  .legend { display: flex; justify-content: space-between; flex-wrap: wrap; gap: .4rem; margin: .2rem 0 .4rem; font: var(--type-caption) var(--font-ui); color: var(--color-ink-2); }
  .legend label { display: inline-flex; align-items: center; gap: .4rem; margin: 0; }
  .workspace { min-inline-size: 0; padding: 0; margin: 0; --pane-head-height: 2.3rem; --pane-height: clamp(12rem, 39dvh, 36rem); --block-color: var(--color-status-info); --block-bg: color-mix(in srgb,var(--block-color) 16%,var(--color-surface-1)); display: grid; grid-template-columns: minmax(0,1fr) clamp(2rem,4vw,4.4rem) minmax(0,1fr) .85rem; overflow: hidden; border: 1px solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-1); }
  .link-column { border-inline: 1px solid var(--color-line-2); background: var(--color-surface-2); }
  .separator-head { height: var(--pane-head-height); box-sizing: border-box; border-bottom: 1px solid var(--color-line-2); }
  .links { height: var(--pane-height); overflow: hidden; position: relative; }
  .links svg { width: 100%; height: 100%; }
  path { fill: var(--block-bg); stroke: var(--block-color); stroke-width: 1; vector-effect: non-scaling-stroke; }
  path.active { stroke-width: 2; } path.added { fill: color-mix(in srgb,var(--color-diff-add) 18%,var(--color-surface-1)); stroke: var(--color-diff-add); }
  .links button.arrow { min-height: var(--line-height); min-width: 1.2em; height: var(--line-height); border: 0; padding: 0; background: transparent; position: absolute; color: var(--block-color); font: bold 17px/var(--line-height) var(--font-ui); user-select: none; }
  .source { left: 4px; } .target { right: 4px; }
  .overview { align-self: end; position: relative; height: var(--pane-height); background: var(--color-surface-2); border-inline-start: 1px solid var(--color-line-2); }
  .workspace .overview button { position: absolute; min-height: 8px; width: 100%; padding: 0; border: 0; height: 8px; border-radius: 0; background: var(--color-status-info); }
  .overview button.active { outline: 1px solid var(--color-ink-1); outline-offset: -1px; }
  .overview button.complete { background: var(--color-diff-add); }
  .picked { font: var(--type-caption) var(--font-ui); margin-top: .35rem; }
  @media(max-width: 44rem) {
    .workspace { --pane-height: clamp(7.5rem, 18dvh, 11rem); grid-template-columns: minmax(0,1fr); }
    .link-column, .overview { display: none; }
    .workspace > :global(.pane + .pane), .workspace > :global(.pane:last-of-type) { border-top: 1px solid var(--color-line-2); }
  }
</style>
