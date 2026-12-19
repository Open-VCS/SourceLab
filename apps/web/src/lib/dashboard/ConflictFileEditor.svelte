<script lang="ts">
  import { tick } from 'svelte';
  import type { ConflictPreview } from '$lib/api/pull-conflicts';
  import { assembled, choose, conflicts, hunkLine, unresolved, type Draft } from './conflict-draft';

  let { file, draft, source, target, locked, update }: {
    file: ConflictPreview['files'][number]; draft: Draft; source: string; target: string;
    locked: boolean; update: (next: Draft) => void;
  } = $props();
  const sides = ['source', 'target'] as const;
  const uid = $props.id();
  const hunks = $derived(conflicts(draft));
  const hunk = $derived(hunks[draft.current]);
  const output = $derived(assembled(draft));
  const remaining = $derived(unresolved(draft));
  let editor = $state<HTMLTextAreaElement>();
  let confirmReset = $state(false);
  // Text files can begin with hundreds of common lines: the result pane
  // should open at the conflict, not at the top of the file.
  $effect(() => {
    if (draft.manual !== null) return;
    const line = hunkLine(draft, draft.current);
    const element = editor;
    if (element) void tick().then(() => {
      element.scrollTop = Math.max(0, line - 1) * (parseFloat(getComputedStyle(element).lineHeight) || 20);
    });
  });
  function setCurrent(i: number) {
    if (i >= 0 && i < hunks.length) update({ ...draft, current: i });
  }
  function edit() {
    update({ ...draft, manual: output, reviewing: false });
    void tick().then(() => editor?.focus());
  }
  function reset() {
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
  <fieldset class="sides" aria-label={draft.manualOnly ? 'Whole file choices' : 'Choices for this conflict'}>
    {#each sides as side}
      {@const selected = draft.manual === null && draft.choices[draft.current] === side}
      <button class="side" class:selected type="button" aria-pressed={selected}
        aria-label={draft.manualOnly ? `Use ${side} file` : `Accept ${side} for conflict ${draft.current + 1}`}
        disabled={locked || draft.manual !== null} onclick={() => update(choose(draft, draft.current, side))}>
        <span class="side-heading"><strong>{side === 'source' ? 'Source' : 'Target'}</strong><code>{side === 'source' ? source : target}</code></span>
        <code class="chunk">{hunk[side] || 'No lines on this side'}</code>
        <span class="choice">{selected ? `✓ Accepted ${side}` : draft.manualOnly ? `Use ${side} file` : `Accept ${side}`}</span>
      </button>
    {/each}
  </fieldset>
{/if}
<div class="hunk-heading">
  <label for="{uid}-result">{remaining ? 'Result preview' : 'Resolved content'} for {file.path}</label>
  {#if draft.manual === null}
    <button type="button" disabled={locked} onclick={edit}>Edit entire result</button>
  {:else if !confirmReset}
    <button type="button" disabled={locked} onclick={() => confirmReset = true}>Return to choices</button>
  {:else}
    <div class="settings-actions"><span>Discard manual edits?</span>
      <button type="button" onclick={() => confirmReset = false}>Keep edits</button>
      <button type="button" onclick={reset}>Use hunk choices</button>
    </div>
  {/if}
</div>
<textarea bind:this={editor} id="{uid}-result" value={output} readonly={locked || draft.manual === null}
  wrap="off" spellcheck="false" rows="8" oninput={(event) => setText(event.currentTarget.value)}></textarea>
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
  .hunk-heading h3, .hunk-heading p, .hunk-heading label { margin: 0; }
  h3 { font: 600 var(--type-body) var(--font-ui); }
  .sides { display: grid; grid-template-columns: repeat(2,minmax(0,1fr)); gap: var(--space-2); min-inline-size: 0; border: 0; margin: 0; padding: 0; }
  button.side { width: 100%; min-width: 0; display: flex; align-items: stretch; flex-direction: column; gap: var(--space-2); text-align: left; white-space: normal; padding: var(--space-2); }
  .side-heading { justify-content: flex-start; }
  .side-heading code, .hunk-heading label { overflow-wrap: anywhere; }
  .side-heading code { font-family: var(--font-mono); }
  .side.selected { box-shadow: inset 0 0 0 2px var(--color-signal-1); }
  .side-heading strong { color: var(--color-ink-1); }
  .side-heading code, small { color: var(--color-ink-2); font: var(--type-caption) var(--font-ui); }
  .chunk { border-inline-start: 3px solid var(--color-line-2); background: var(--color-surface-1); color: var(--color-ink-1); padding: var(--space-2); display: block; flex: 1; white-space: pre-wrap; overflow-wrap: anywhere; max-height: 12rem; overflow: auto; text-transform: none; tab-size: 4; font: var(--type-code) var(--font-mono); }
  .choice { font-weight: 600; color: var(--color-signal-1); }
  textarea { background: var(--color-surface-1); color: var(--color-ink-1); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); padding: var(--space-2); resize: vertical; width: 100%; box-sizing: border-box; tab-size: 4; font: var(--type-code) var(--font-mono); }
  @media (max-width: 38rem) { .sides { grid-template-columns: 1fr; } .chunk { max-height: 7rem; } }
</style>
