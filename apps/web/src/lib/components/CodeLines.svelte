<script lang="ts">
  import { maxVisibleSourceLines } from '$lib/repositories/source-lines';

  let codeView: HTMLDivElement;

  export const scrollToLine = (line: number, focus: boolean): void => {
    const row = codeView?.querySelector<HTMLElement>(`[id="L${line}"]`);
    row?.scrollIntoView?.({ block: 'center', inline: 'nearest' });
    if (focus) row?.querySelector('button')?.focus({ preventScroll: true });
  };

  type Props = { lines: readonly string[]; language: string; wrap: boolean; selected: { start: number; end: number } | null; onSelect: (line: number, event: MouseEvent) => void };
  let { lines, language, wrap, selected, onSelect }: Props = $props();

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

<div bind:this={codeView} class="code-view" class:code-view--wrap={wrap} data-language={language}>
  {#each lines.slice(0, maxVisibleSourceLines) as line, index}
    <div id={`L${index + 1}`} class="code-line" class:code-line--selected={selected !== null && index + 1 >= selected.start && index + 1 <= selected.end}>
      <button type="button" class="line-number" aria-label={`Select line ${index + 1}`} aria-pressed={selected !== null && index + 1 >= selected.start && index + 1 <= selected.end} onclick={(event) => onSelect(index + 1, event)}>{index + 1}</button><code>{@html highlight(line || ' ')}</code>
    </div>
  {/each}
</div>

<style>
  .code-view { max-height: 75vh; overflow: auto; padding: var(--space-3) 0; color: var(--color-ink-1); background: var(--color-surface-2); font: var(--type-code) var(--font-mono); }
  .code-line { display: flex; min-height: 1.6em; white-space: pre; }
  .code-view--wrap .code-line { white-space: pre-wrap; overflow-wrap: anywhere; }
  .line-number { position: sticky; left: 0; width: 4.5em; flex: 0 0 4.5em; border: 0; padding: 0 var(--space-3); color: var(--color-ink-3); background: var(--color-surface-2); text-align: right; cursor: pointer; }
  .code-line--selected, .code-line--selected .line-number { background: var(--color-surface-selected); }
  :global(.token-keyword) { color: var(--color-signal-1); font-weight: 600; }
  :global(.token-comment) { color: var(--color-ink-3); font-style: italic; }
</style>
