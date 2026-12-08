<script lang="ts">
  import type { Snippet } from 'svelte';
  import type { CompareFile } from '$lib/api/lore';
  import { type PatchLine, type ReviewSide, reviewPatchLines } from '$lib/repositories/review-patch';

  type Props = {
    files: readonly CompareFile[];
    chooseLine?: (path: string, side: ReviewSide, line: number, end: number) => void;
    afterLine?: Snippet<[string, PatchLine]>;
  };
  let { files, chooseLine, afterLine }: Props = $props();

  function rangeEnd(lines: PatchLine[], current: PatchLine, side: ReviewSide): number {
    const line = current[side] ?? 0;
    let end = line;
    for (const candidate of lines) {
      const number = candidate[side] ?? 0;
      if (candidate.hunk === current.hunk && number > end && number < line + 200) end = number;
    }
    return end;
  }

  const marker = (kind: PatchLine['kind']): string => {
    switch (kind) {
      case 'add':
        return '+';
      case 'delete':
        return '−';
      case 'hunk':
        return '@';
      default:
        return '';
    }
  };
</script>

{#if files.length === 0}
  <p class="diff-empty" role="status">No changes between these revisions.</p>
{:else}
  <div class="diff-files">
    {#each files as file (file.path)}
      <section class="diff-file" aria-label={file.path}>
        <header class="diff-file-header">
          <span class="diff-path">{file.path}</span>
          <span class="diff-action diff-action--{file.action}">{file.action}</span>
          <span class="diff-counts">
            {#if !file.binary}
              <span class="diff-additions">+{file.additions}</span>
              <span class="diff-deletions">−{file.deletions}</span>
            {:else}
              <span>binary</span>
            {/if}
          </span>
        </header>
        {#if file.binary}
          <p class="diff-binary">Binary file changed; no textual diff.</p>
        {:else}
          {@const patch = reviewPatchLines(file)}
          <div class="diff-body">
            {#each patch.lines as line, index (index)}
              <div class="diff-line diff-line--{line.kind}">
                {#if file.review_hunks}
                  {#each ['base', 'head'] as sideValue (sideValue)}
                    {@const side = sideValue as ReviewSide}
                    {@const number = line[side]}
                    {#if number && chooseLine}
                      <button class="diff-number" type="button"
                        aria-label={`Comment on ${file.path}, ${side === 'base' ? 'old' : 'new'} line ${number}`}
                        onclick={() => chooseLine?.(file.path, side, number, rangeEnd(patch.lines, line, side))}>{number}</button>
                    {:else}<span aria-hidden="true" class="diff-number">{number ?? ''}</span>{/if}
                  {/each}
                {/if}
                <span class="diff-marker" aria-hidden="true">{marker(line.kind)}</span><code>{line.text || ' '}</code>
              </div>
              {#if afterLine && (line.base || line.head)}{@render afterLine(file.path, line)}{/if}
            {/each}
            {#if patch.total > patch.lines.length}
              <p class="diff-truncated" role="status">
                Showing the first {patch.lines.length} of {patch.total} patch lines.
              </p>
            {/if}
          </div>
        {/if}
      </section>
    {/each}
  </div>
{/if}

<style>
  .diff-files { display: grid; gap: var(--space-5); margin-top: var(--space-5); }
  .diff-file { overflow: hidden; border: 1px solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-2); }
  .diff-file-header { display: flex; align-items: center; gap: var(--space-3); padding: var(--space-3) var(--space-4); border-bottom: 1px solid var(--color-line-1); background: var(--color-surface-1); }
  .diff-path { min-width: 0; overflow-wrap: anywhere; color: var(--color-ink-1); font: var(--type-code) var(--font-mono); }
  .diff-action { border-radius: 999px; padding: 0 var(--space-2); color: var(--color-ink-2); background: var(--color-surface-3); font: var(--type-caption) var(--font-ui); text-transform: uppercase; letter-spacing: 0.04em; }
  .diff-action--add { color: var(--color-status-info); }
  .diff-action--delete { color: var(--color-status-error); }
  .diff-counts { display: flex; gap: var(--space-2); margin-left: auto; font: var(--type-caption) var(--font-mono); }
  .diff-additions { color: var(--color-status-info); }
  .diff-deletions { color: var(--color-status-error); }
  .diff-body { max-height: 60vh; overflow: auto; padding: var(--space-2) 0; background: var(--color-surface-2); font: var(--type-code) var(--font-mono); }
  .diff-line { display: flex; min-height: 1.6em; white-space: pre; }
  .diff-line code { display: block; padding-right: var(--space-4); }
  .diff-number { width: 4.5em; flex: 0 0 4.5em; text-align: end; padding-inline: var(--space-1); color: var(--color-ink-2); }
  button.diff-number { border: 0; background: none; font: inherit; cursor: pointer; }
  button.diff-number:hover, button.diff-number:focus-visible { background: var(--color-surface-selected); color: var(--color-signal-1); }
  .diff-marker { width: 2.2em; flex: 0 0 2.2em; color: var(--color-ink-3); text-align: center; user-select: none; }
  .diff-line--add { background: color-mix(in srgb, var(--color-status-info) 14%, transparent); }
  .diff-line--delete { background: color-mix(in srgb, var(--color-status-error) 14%, transparent); }
  .diff-line--hunk { color: var(--color-signal-1); background: var(--color-surface-3); }
  .diff-line--meta { color: var(--color-ink-3); }
  .diff-binary, .diff-truncated { margin: 0; padding: var(--space-3) var(--space-4); color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .diff-truncated { border-top: 1px solid var(--color-line-1); }
</style>
