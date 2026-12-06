<script lang="ts">
  import { findSourceLines, maxVisibleSourceLines } from '$lib/repositories/source-lines';

  let codeView: HTMLDivElement;

  export const scrollToLine = (line: number, focus: boolean): void => {
    const row = codeView?.querySelector<HTMLElement>(`[id="L${line}"]`);
    row?.scrollIntoView?.({ block: 'center', inline: 'nearest' });
    if (focus) row?.querySelector('button')?.focus({ preventScroll: true });
  };

  type Props = { lines: readonly string[]; language: string; wrap: boolean; selected: { start: number; end: number } | null; onSelect: (line: number, event: MouseEvent) => void };
  let { lines, language, wrap, selected, onSelect }: Props = $props();
  let query = $state('');
  let matchIndex = $state(-1);
  let matches = $derived(findSourceLines(lines, query));
  let currentMatch = $derived(matches[matchIndex]);

  const moveMatch = (direction: 1 | -1): void => {
    if (!matches.length) return;
    matchIndex = matchIndex < 0
      ? (direction === 1 ? 0 : matches.length - 1)
      : (matchIndex + direction + matches.length) % matches.length;
    const line = matches[matchIndex];
    const row = codeView.querySelector<HTMLElement>(`[id="L${line}"]`);
    if (row) {
      const top = row.getBoundingClientRect().top - codeView.getBoundingClientRect().top;
      // Prefer scrolling inside the pane; reveal it on the page only when needed.
      codeView.scrollTop += top - row.offsetHeight;
      row.scrollIntoView?.({ block: 'nearest', inline: 'nearest' });
    }
  };

  const submitSearch = (event: SubmitEvent): void => {
    event.preventDefault();
    moveMatch(1);
  };

  const escapedTokens = (source: string): string[] => {
    // Conservative, dependency-free fallback: tokenize common keywords/comments/strings,
    // then escape every fragment before exposing it to the DOM.
    const escaped = source.replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;');
    const known = /(const|let|var|function|return|if|else|for|while|class|import|from|export|async|await|def|fn|pub|struct|package|func|type|SELECT|FROM|WHERE)/;
    return escaped.split(known).map((part) => known.test(part) ? `<span class="token-keyword">${part}</span>` : part);
  };
  const highlight = (line: string): string => {
    // Highlight only known source-like extensions; plain text remains plain.
    if (!['js','jsx','ts','tsx','py','go','rs','java','c','h','cpp','css','html','json','sql','sh'].includes(language)) return line.replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;');
    const comment = /^(\s*)(\/\/|#)(.*)$/.exec(line);
    if (comment) return `${comment[1] ?? ''}<span class="token-comment">${comment[2] ?? ''}${(comment[3] ?? '').replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;')}</span>`;
    return escapedTokens(line).join('');
  };
</script>

<!-- biome-ignore lint/a11y/useSemanticElements: <form role="search"> is a valid search landmark; wrapping it in <search> would only duplicate the landmark. -->
<form class="source-find" role="search" aria-label="Find in this file" onsubmit={submitSearch}>
  <label class="source-find__query">
    <span>Find in file</span>
    <input type="search" bind:value={query} oninput={() => matchIndex = -1} />
  </label>
  <button type="button" disabled={matches.length === 0} onclick={() => moveMatch(-1)}>Previous match</button>
  <button type="submit" disabled={matches.length === 0}>Next match</button>
  <span class="source-find__status" role="status">
    {#if query.trim()}
      {#if matches.length === 0}
        No matches in visible source.
      {:else if currentMatch === undefined}
        {matches.length} matching {matches.length === 1 ? 'line' : 'lines'}
      {:else}
        {matchIndex + 1} of {matches.length} matching {matches.length === 1 ? 'line' : 'lines'}, line {currentMatch}
      {/if}
    {/if}
  </span>
</form>

<div bind:this={codeView} class="code-view" class:code-view--wrap={wrap} data-language={language}>
  {#each lines.slice(0, maxVisibleSourceLines) as line, index}
    <div id={`L${index + 1}`} class="code-line" class:code-line--match={currentMatch === index + 1} class:code-line--selected={selected !== null && index + 1 >= selected.start && index + 1 <= selected.end}>
      <button type="button" class="line-number" aria-current={currentMatch === index + 1 ? 'true' : undefined} aria-label={`Select line ${index + 1}`} aria-pressed={selected !== null && index + 1 >= selected.start && index + 1 <= selected.end} onclick={(event) => onSelect(index + 1, event)}>{index + 1}</button><code>{@html highlight(line || ' ')}</code>
    </div>
  {/each}
</div>

<style>
  .source-find { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); padding: var(--space-2) var(--space-4); font: var(--type-caption) var(--font-ui); }
  .source-find__query { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); max-width: 100%; }
  .source-find input, .source-find button { padding: var(--space-1) var(--space-2); border: 1px solid var(--color-line-1); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-1); font: inherit; }
  .source-find input { width: 20ch; max-width: 100%; }
  .source-find button:not(:disabled) { cursor: pointer; }
  .source-find button:disabled, .source-find__status { color: var(--color-ink-3); }

  .code-view { max-height: 75vh; overflow: auto; padding: var(--space-3) 0; color: var(--color-ink-1); background: var(--color-surface-2); font: var(--type-code) var(--font-mono); }
  .code-line { display: flex; min-height: 1.6em; white-space: pre; }
  .line-number { position: sticky; left: 0; width: 4.5em; flex: 0 0 4.5em; border: 0; padding: 0 var(--space-3); color: var(--color-ink-3); background: var(--color-surface-2); text-align: right; cursor: pointer; }
  .code-line--match .line-number { box-shadow: inset 3px 0 var(--color-signal-1); color: var(--color-signal-1); font-weight: 600; }
  .code-view--wrap .code-line { white-space: pre-wrap; overflow-wrap: anywhere; }
  .code-line--selected, .code-line--selected .line-number { background: var(--color-surface-selected); }
  :global(.token-keyword) { color: var(--color-signal-1); font-weight: 600; }
  :global(.token-comment) { color: var(--color-ink-3); font-style: italic; }
</style>
