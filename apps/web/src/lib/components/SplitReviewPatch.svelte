<script lang="ts">
  import type { Snippet } from 'svelte';
  import { splitReviewSections, type PatchLine, type ReviewSide } from '$lib/repositories/review-patch';
  import Icon from './Icon.svelte';

  let { path, base, head, lines, diffLine, inline }: {
    path: string; base?: string; head?: string; lines: PatchLine[];
    diffLine: Snippet<[string, PatchLine, PatchLine[], readonly ReviewSide[]]>;
    inline: Snippet<[string, PatchLine]>;
  } = $props();

  const sections = $derived(splitReviewSections(lines));
  const changes = $derived(sections.filter((section) => section.change));
  let current = $state(1);
  const selected = $derived(Math.min(current, changes.length));
  let view = $state<HTMLElement>();
  function jump(change: number) {
    if (change < 1 || change > changes.length) return;
    current = change;
    view?.querySelector(`[data-change="${change}"]`)?.scrollIntoView({ block: 'nearest' });
  }
</script>

<div class="split-review" bind:this={view}>
  <header class="split-header">
    {#if changes.length}
      <fieldset class="change-nav" aria-label={`Navigate changes in ${path}`}>
        <label>Change
          <select aria-label="Choose change" value={selected} onchange={(event) => jump(Number(event.currentTarget.value))}>
            {#each changes as change (change.change)}
              <option value={change.change}>{change.change} of {changes.length} · −{change.removed} +{change.added}</option>
            {/each}
          </select>
        </label>
        <button type="button" aria-label="Previous change" title="Previous change" disabled={selected <= 1} onclick={() => jump(selected - 1)}><Icon name="arrow-left" /></button>
        <button type="button" aria-label="Next change" title="Next change" disabled={selected === changes.length} onclick={() => jump(selected + 1)}><Icon name="arrow-right" /></button>
      </fieldset>
    {/if}
    <div class="columns pane-headings">
      <span>Before {#if base}<code title={base}>{base.slice(0, 8)}</code>{/if}</span>
      <span>After {#if head}<code title={head}>{head.slice(0, 8)}</code>{/if}</span>
    </div>
  </header>

  {#each sections as section, index (index)}
    {@const paired = Math.min(section.removed, section.added)}
    <div class="columns block" data-change={section.change || undefined}
      class:selected={section.change !== 0 && section.change === selected}
      class:insertion={section.added && !section.removed} class:deletion={section.removed && !section.added}>
      {#each section.rows as row, index (index)}
        {#if row.kind === 'shared'}
          <div class="across" style:grid-row={2 * index + 1}>{@render diffLine(path, row.line, lines, [])}</div>
        {:else}
          <div class="diff-pair" style:grid-row={2 * index + 1}>
            <div class="diff-pane diff-pane--base" class:blank={!row.base}>{#if row.base}{@render diffLine(path, row.base, lines, ['base'])}{/if}</div>
            <div class="diff-pane" class:blank={!row.head}>{#if row.head}{@render diffLine(path, row.head, lines, ['head'])}{/if}</div>
          </div>
          <div class="annotations across" style:grid-row={2 * index + 2}>
            {#if row.base}{@render inline(path, row.base)}{/if}
            {#if row.head && row.head !== row.base}{@render inline(path, row.head)}{/if}
          </div>
        {/if}
      {/each}
      {#if section.change}
        {#if paired}
          <div aria-hidden="true" class="ribbon straight" style:grid-row={`1 / ${2 * paired}`}></div>
        {/if}
        {#if section.added !== section.removed}
          <svg aria-hidden="true" class="ribbon curve" viewBox="0 0 100 100" preserveAspectRatio="none"
            style:grid-row={`${2 * paired + 1} / ${2 * section.rows.length}`}>
            <path d={section.added > section.removed ? 'M0 0 H100 V100 C50 100 50 0 0 0Z' : 'M0 0 H100 C50 0 50 100 0 100Z'} />
          </svg>
        {/if}
      {/if}
    </div>
  {/each}
</div>

<style>
  .split-review { --gutter: clamp(1.125rem, 3%, 2.25rem); --rule: var(--border-width) solid var(--color-line-1); }
  .columns { display: grid; grid-template-columns: minmax(0, 1fr) var(--gutter) minmax(0, 1fr); }
  .split-header { position: sticky; top: 0; z-index: 2; background: var(--color-surface-1); font: var(--type-caption) var(--font-ui); }
  .change-nav { margin: 0; border: 0; min-width: 0; display: flex; gap: var(--space-1); align-items: center; padding: var(--space-1) var(--space-2); border-bottom: var(--rule); }
  .change-nav label { display: inline-flex; align-items: center; gap: var(--space-2); margin-inline-end: auto; font-weight: 600; }
  .change-nav select, .change-nav button { min-height: 1.875rem; border: var(--rule); border-radius: var(--radius-control); background: var(--color-surface-2); color: var(--color-ink-1); font: inherit; }
  .change-nav button { display: grid; place-items: center; min-width: 2rem; }
  .change-nav button:disabled { opacity: .45; }
  .pane-headings { border-bottom: var(--rule); }
  .pane-headings span { display: flex; flex-wrap: wrap; gap: var(--space-2); padding: var(--space-2); font-weight: 650; }
  .pane-headings span:last-child, .diff-pane:last-child { grid-column: 3; }
  .pane-headings code { color: var(--color-ink-3); font: var(--type-caption) var(--font-mono); }
  .block { --tint: var(--color-ink-3); scroll-margin-block-start: 5rem; }
  .block.insertion { --tint: var(--color-diff-add); }
  .block.deletion { --tint: var(--color-status-error); }
  .block.selected { --tint: var(--color-diff-selected); }
  .across, .diff-pair { grid-column: 1 / -1; }
  .diff-pair { display: grid; grid-template-columns: subgrid; }
  .diff-pane { min-width: 0; display: flex; }
  .diff-pane :global(.diff-line) { min-width: 0; width: 100%; }
  .diff-pane--base, .pane-headings span:first-child { border-inline-end: var(--rule); }
  .diff-pane:last-child, .pane-headings span:last-child { border-inline-start: var(--rule); }
  .blank { background: repeating-linear-gradient(135deg, transparent 0 4px, color-mix(in srgb, var(--color-ink-3) 10%, transparent) 4px 5px); }
  .annotations { z-index: 1; background: var(--color-surface-2); }
  .ribbon { pointer-events: none; grid-column: 2; color: color-mix(in srgb, var(--tint) 38%, transparent); }
  .straight { background: currentColor; }
  .curve { width: 100%; height: 100%; min-height: 0; overflow: visible; }
  .curve path { fill: currentColor; stroke: var(--tint); stroke-width: 1; vector-effect: non-scaling-stroke; }
  @media (max-width: 640px) {
    .split-review { --gutter: .75rem; }
    .change-nav button, .change-nav select { min-height: 2.5rem; }
    .change-nav button { min-width: 2.5rem; }
  }
</style>
