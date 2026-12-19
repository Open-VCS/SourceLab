<script lang="ts">
  import { tick } from 'svelte';
  import SyntaxTokens from '$lib/components/SyntaxTokens.svelte';
  import { type SyntaxToken, syntaxLanguageForPath } from '$lib/repositories/syntax-language';
  import type { Draft, Side } from './conflict-draft';
  import { lineHeight, visibleGroups, type Pane } from './merge-pane';

  let { pane, path, side, branch, draft, locked, select, onMove }: {
    pane: Pane; path: string; side: Side; branch: string; draft: Draft;
    locked: boolean; select: (index: number, side: Side) => void;
    onMove: (top: number, user: boolean) => void;
  } = $props();
  const name = $derived(side === 'source' ? 'Source' : 'Target');
  const grammar = $derived(syntaxLanguageForPath(path));
  const uid = $props.id();
  let root = $state<HTMLElement>();
  let top = $state(0);
  let height = $state(300);
  let highlighted = $state.raw<readonly (readonly SyntaxToken[])[]>();
  const groups = $derived(visibleGroups(pane, top, height));
  $effect(() => {
    const lang = grammar;
    const lines = pane.lines;
    let active = true;
    highlighted = undefined;
    if (lang) void import('$lib/repositories/syntax-highlight').then(({ highlightLines }) => {
      if (active) highlighted = highlightLines(lines, lang);
    }).catch(() => {});
    return () => { active = false; };
  });

  let programmatic: number | undefined;
  export function scrollToPixel(value: number) {
    if (!root || Math.abs(root.scrollTop - value) < 0.75) return;
    root.scrollTop = value;
    programmatic = root.scrollTop;
    top = root.scrollTop;
    onMove(top, false);
  }
  export function reveal(index: number) {
    const block = pane.blocks.find(b => b.hunk === index);
    if (block) scrollToPixel(Math.max(0, (block.top - (height < 8 * lineHeight ? 1 : 3)) * lineHeight));
  }
  function moved(element: HTMLElement) {
    top = element.scrollTop;
    const user = programmatic === undefined || Math.abs(top - programmatic) > 0.75;
    programmatic = undefined;
    onMove(top, user);
  }
  function restoreFocus(id: number) {
    // A selected block may rerender when navigation moves the viewport.
    void tick().then(() => root?.querySelector<HTMLButtonElement>(`[data-hunk="${id}"]`)?.focus({preventScroll:true}));
  }
</script>

<div class="pane">
  <div class="pane-head"><strong id="{uid}-title">{name}</strong><code>{branch}</code><small>{pane.lines.length} lines</small></div>
  <!-- svelte-ignore a11y_no_noninteractive_tabindex (An independent scroll pane must be reachable with a keyboard.) -->
  <!-- biome-ignore lint/a11y/noNoninteractiveTabindex: Keyboard users need to scroll through either entire file. -->
  <section class="scroll syntax-code" data-language={grammar ?? 'text'} aria-labelledby="{uid}-title" tabindex="0" bind:this={root}
    bind:clientHeight={height} onscroll={(e) => moved(e.currentTarget)}>
    {#if pane.height === 0}<p>Empty file</p>{/if}
    <div class="space" style:height={`${pane.height * lineHeight}px`}>
      <div class="visible" style:top={`${(groups[0]?.at ?? 0) * lineHeight}px`}>
        {#each groups as group (group.at)}
          {#snippet rows()}
            {#each group.rows as row, i (i)}
              <span class="line"><span class="number" aria-hidden="true">{row.line === null ? '·' : row.line + 1}</span><code>{#if row.line === null}<em>No lines on this side</em>{:else if row.text}<SyntaxTokens text={row.text} tokens={highlighted?.[row.line]} />{/if}</code></span>
            {/each}
          {/snippet}
          {#if group.block}
            {@const block = group.block}
            {@const chosen = draft.manual === null && draft.choices[block.hunk] === side}
            <button type="button" class="block" class:active={draft.current === block.hunk}
              class:chosen class:added={block.added} data-hunk={block.hunk}
              aria-pressed={chosen} aria-label={`Accept ${side} for conflict ${block.hunk + 1}`}
              title={`Accept ${side} for conflict ${block.hunk + 1}`} disabled={locked || draft.manual !== null}
              onclick={(e) => { const keyboard = e.detail === 0; select(block.hunk, side); if (keyboard) restoreFocus(block.hunk); }}>
              {@render rows()}
            </button>
          {:else}
            <div class="context">{@render rows()}</div>
          {/if}
        {/each}
      </div>
    </div>
  </section>
</div>

<style>
  .pane { min-width: 0; }
  .pane-head { box-sizing: border-box; height: var(--pane-head-height); display: flex; gap: .6rem; align-items: center; padding: 0 .7rem; border-bottom: 1px solid var(--color-line-2); background: var(--color-surface-2); }
  .pane-head strong { font: 650 var(--type-meta) var(--font-ui); }
  .pane-head code { color: var(--color-ink-2); font: var(--type-caption) var(--font-mono); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .pane-head small { margin-inline-start: auto; flex-shrink: 0; font: var(--type-caption) var(--font-ui); color: var(--color-ink-3); }
  .scroll { height: var(--pane-height); overflow: auto; scrollbar-width: thin; position: relative; font: var(--type-code) var(--font-mono); background: var(--color-surface-1); }
  .scroll:focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: -2px; }
  .space { position: relative; min-width: 100%; }
  .visible { position: absolute; inset-inline-start: 0; min-width: 100%; width: max-content; }
  .line { display: flex; height: var(--line-height); align-items: center; gap: .75rem; }
  .line code { font: inherit; white-space: pre; tab-size: 4; padding-inline-end: 1.25em; }
  .number { user-select: none; color: var(--color-ink-3); font: inherit; font-size: .85em; text-align: end; min-width: 4ch; padding-inline-start: .35rem; }
  .context, .pane button.block { min-width: 100%; }
  .pane button.block { display: block; position: relative; border: 0; border-radius: 0; padding: 0; margin: 0; min-height: 0; text-transform: none; text-align: start; font: inherit; font-weight: normal; color: var(--color-ink-1); box-shadow: inset 3px 0 var(--block-color); background: var(--block-bg); }
  button.block:disabled { opacity: 1; }
  button.block:focus-visible, button.block:hover:not(:disabled) { outline: 2px solid var(--block-color); outline-offset: -2px; }
  button.block.chosen { box-shadow: inset 5px 0 var(--color-diff-add); }
  button.block.added { --block-color: var(--color-diff-add); --block-bg: color-mix(in srgb,var(--block-color) 18%,var(--color-surface-1)); }
  em, p { color: var(--color-ink-2); }
  p { padding: .5rem; }
</style>
