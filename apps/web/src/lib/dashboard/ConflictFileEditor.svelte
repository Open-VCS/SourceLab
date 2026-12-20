<script lang="ts">
  import HighlightedSource from '$lib/components/HighlightedSource.svelte';
  import { tick } from 'svelte';
  import MergeConflictWorkspace from './MergeConflictWorkspace.svelte';
  import { conflictRanges } from './conflict-ranges';
  import type { ConflictPreview } from '$lib/api/pull-conflicts';
  import { assembled, choose, conflicts, hunkLine, unresolved, type Draft } from './conflict-draft';

  let { file, draft, source, target, locked, update }: {
    file: ConflictPreview['files'][number]; draft: Draft; source: string; target: string;
    locked: boolean; update: (next: Draft) => void;
  } = $props();
  const sides = ['source', 'target'] as const;
  const uid = $props.id();
  const ranges = $derived(conflictRanges(file));
  const hunks = $derived(conflicts(draft));
  const hunk = $derived(hunks[draft.current]);
  const output = $derived(assembled(draft));
  const remaining = $derived(unresolved(draft));
  let editor = $state<HTMLTextAreaElement>();
  let preview = $state<HTMLElement>();
  let previewManual = $state(false);
  const editing = $derived(draft.manual !== null && !previewManual);
  let confirmReset = $state(false);
  // Text files can begin with hundreds of common lines: the result pane
  // should open at the conflict, not at the top of the file.
  $effect(() => {
    if (draft.manual !== null) return;
    const line = hunkLine(draft, draft.current);
    const element = preview;
    if (element) void tick().then(() => {
      element.scrollTop = Math.max(0, line - 1) * (parseFloat(getComputedStyle(element).lineHeight) || 20);
    });
  });
  function setCurrent(i: number) {
    if (i >= 0 && i < hunks.length) update({ ...draft, current: i });
  }
  function edit() {
    previewManual = false;
    update({ ...draft, manual: output, reviewing: false });
    void tick().then(() => editor?.focus());
  }
  function reset() {
    previewManual = false;
    update({ ...draft, manual: null, reviewing: false });
    confirmReset = false;
  }
  function setText(value: string) {
    // HTML textareas present CRLF as LF. Preserve homogeneous CRLF files
    // when explicitly editing by hand. Hunk choices never normalize bytes.
    const sourceText = draft.manual ?? output;
    if (sourceText.includes('\r\n') && !sourceText.replaceAll('\r\n', '').includes('\n')) {
      value = value.replaceAll('\n', '\r\n');
    }
    update({ ...draft, manual: value, reviewing: false, dirty: true });
  }
</script>

{#if hunk}
  <div class="hunk-heading">
    <div><h3>{draft.manualOnly ? 'Compare whole files' : `Conflict ${draft.current + 1} of ${hunks.length}`}</h3>
    {#if !draft.manualOnly && draft.manual === null}<small>Result line {hunkLine(draft, draft.current) + 1}</small>{/if}</div>
    {#if hunks.length > 1}
      <div class="settings-actions">
        <button type="button" disabled={draft.current === 0} onclick={() => setCurrent(draft.current - 1)}>Previous conflict</button>
        <button type="button" disabled={draft.current + 1 === hunks.length} onclick={() => setCurrent(draft.current + 1)}>Next conflict</button>
      </div>
    {/if}
  </div>
  {#if draft.manualOnly}<p>This preview does not identify individual conflict lines. Compare the complete files and review the result manually.</p>{/if}
  {#if ranges[draft.current]}
    <MergeConflictWorkspace {file} {draft} {locked} {source} {target} {ranges} navigate={setCurrent}
      select={(index, side) => update(choose({ ...draft, current: index }, index, side))} />
  {:else}
  {#if !draft.manualOnly}<p>These alternatives cannot be placed uniquely in both files. Showing the exact conflict text instead.</p>{/if}
  <fieldset class="sides" aria-label={draft.manualOnly ? 'Whole file choices' : 'Choices for this conflict'}>
    {#each sides as side}
      {@const selected = draft.manual === null && draft.choices[draft.current] === side}
      <button class="side" class:selected type="button" aria-pressed={selected}
        aria-label={draft.manualOnly ? `Use ${side} file` : `Accept ${side} for conflict ${draft.current + 1}`}
        disabled={locked || draft.manual !== null} onclick={() => update(choose(draft, draft.current, side))}>
        <span class="side-heading"><strong>{side === 'source' ? 'Source' : 'Target'}</strong><code>{side === 'source' ? source : target}</code></span>
        <code class="chunk">{#if hunk[side]}<HighlightedSource path={file.path} text={hunk[side]} />{:else}No lines on this side{/if}</code>
        <span class="choice">{selected ? `✓ Accepted ${side}` : draft.manualOnly ? `Use ${side} file` : `Accept ${side}`}</span>
      </button>
    {/each}
  </fieldset>
  {/if}
{/if}
<div class="hunk-heading">
  <h3 id="{uid}-result-label">{remaining ? 'Result preview' : 'Resolved content'} for {file.path}</h3>
  {#if draft.manual === null}
    <button type="button" disabled={locked} onclick={edit}>Edit entire result</button>
  {:else if !confirmReset}
    <div class="settings-actions">
      <button type="button" onclick={() => {
        previewManual = editing;
        void tick().then(() => (previewManual ? preview : editor)?.focus());
      }}>{editing ? 'Preview edited result' : 'Continue editing'}</button>
      <button type="button" disabled={locked} onclick={() => confirmReset = true}>Return to choices</button>
    </div>
  {:else}
    <div class="settings-actions"><span>Discard manual edits?</span>
      <button type="button" onclick={() => confirmReset = false}>Keep edits</button>
      <button type="button" onclick={reset}>Use hunk choices</button>
    </div>
  {/if}
</div>
{#if editing}
  <textarea bind:this={editor} aria-labelledby="{uid}-result-label" value={output} readonly={locked}
    wrap="off" spellcheck="false" rows="8" oninput={(event) => setText(event.currentTarget.value)}></textarea>
{:else}
  <!-- svelte-ignore a11y_no_noninteractive_tabindex (Keyboard users need to scroll and copy the result.) -->
  <!-- biome-ignore lint/a11y/noNoninteractiveTabindex: The independently scrollable code region must be keyboard accessible. -->
  <section class="result" bind:this={preview} aria-labelledby="{uid}-result-label" tabindex="0"><pre><code><HighlightedSource path={file.path} text={output} /></code></pre></section>
{/if}
<div class="hunk-heading">
  <p role="status">{draft.reviewing ? 'File marked resolved' : remaining
    ? (draft.manualOnly ? 'Review both versions before marking this file resolved.' : `${remaining} unresolved ${remaining === 1 ? 'conflict' : 'conflicts'}`)
    : 'Review the result, then mark this file resolved.'}</p>
  <button type="button" disabled={locked || draft.reviewing || remaining > 0}
    onclick={() => update({ ...draft, reviewing: true, dirty: true })}>
    {output === '' ? 'Mark empty file resolved' : 'Mark file resolved'}
  </button>
</div>

<style>
  .hunk-heading, .side-heading { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: var(--space-2); }
  .hunk-heading { margin: var(--space-3) 0 var(--space-2); }
  .hunk-heading h3, .hunk-heading p { margin: 0; }
  h3 { font: 600 var(--type-body) var(--font-ui); }
  .sides { display: grid; grid-template-columns: repeat(2,minmax(0,1fr)); gap: var(--space-2); min-inline-size: 0; border: 0; margin: 0; padding: 0; }
  button.side { width: 100%; min-width: 0; display: flex; align-items: stretch; flex-direction: column; gap: var(--space-2); text-align: left; white-space: normal; padding: var(--space-2); }
  .side-heading { justify-content: flex-start; }
  .side-heading code, .hunk-heading h3 { overflow-wrap: anywhere; }
  .side-heading code { font-family: var(--font-mono); }
  .side.selected { box-shadow: inset 0 0 0 2px var(--color-signal-1); }
  .side-heading strong { color: var(--color-ink-1); }
  .side-heading code, small { color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  .chunk { border-inline-start: 3px solid var(--color-line-2); background: var(--color-surface-1); color: var(--color-ink-1); padding: var(--space-2); display: block; flex: 1; white-space: pre-wrap; overflow-wrap: anywhere; max-height: 12rem; overflow: auto; text-transform: none; tab-size: 4; font: var(--type-code) var(--font-mono); }
  .choice { font-weight: 600; color: var(--color-signal-1); }
  .result { height: calc(8lh + 2 * var(--space-2)); min-height: 5lh; overflow: auto; margin: 0; }
  .result pre, .result code { margin: 0; font: inherit; }
  .result, textarea { background: var(--color-surface-1); color: var(--color-ink-1); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); padding: var(--space-2); resize: vertical; width: 100%; box-sizing: border-box; tab-size: 4; font: var(--type-code) var(--font-mono); }
  @media (max-width: 38rem) { .sides { grid-template-columns: 1fr; } .chunk { max-height: 7rem; } }
</style>
