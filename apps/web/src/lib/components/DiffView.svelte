<script lang="ts">
  import type { CompareFile } from '$lib/api/lore';

  type Props = { files: readonly CompareFile[] };
  // biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
  let { files }: Props = $props();

    // biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
  const MAX_RENDERED_LINES = 4000;

  type PatchLine = { kind: 'add' | 'delete' | 'hunk' | 'meta' | 'context'; text: string };

  const classify = (line: string): PatchLine => {
    if (line.startsWith('+++') || line.startsWith('---'))
      return { kind: 'meta', text: line };
    if (line.startsWith('@@')) return { kind: 'hunk', text: line };
    if (line.startsWith('+')) return { kind: 'add', text: line.slice(1) };
    if (line.startsWith('-')) return { kind: 'delete', text: line.slice(1) };
    return { kind: 'context', text: line.startsWith(' ') ? line.slice(1) : line };
  };

  // biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
  const patchLines = (patch: string): PatchLine[] => {
    const lines = patch.split('\n');
    if (lines.length > 0 && lines[lines.length - 1] === '') lines.pop();
    return lines.map(classify);
  };

  // biome-ignore lint/correctness/noUnusedVariables: referenced by the Svelte template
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
          {@const lines = patchLines(file.patch)}
          <div class="diff-body">
            {#each lines.slice(0, MAX_RENDERED_LINES) as line}
              <div class="diff-line diff-line--{line.kind}">
                <span class="diff-marker" aria-hidden="true">{marker(line.kind)}</span><code>{line.text || ' '}</code>
              </div>
            {/each}
            {#if lines.length > MAX_RENDERED_LINES}
              <p class="diff-truncated" role="status">
                Showing the first {MAX_RENDERED_LINES} of {lines.length} patch lines.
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
  .diff-marker { width: 2.2em; flex: 0 0 2.2em; color: var(--color-ink-3); text-align: center; user-select: none; }
  .diff-line--add { background: color-mix(in srgb, var(--color-status-info) 14%, transparent); }
  .diff-line--delete { background: color-mix(in srgb, var(--color-status-error) 14%, transparent); }
  .diff-line--hunk { color: var(--color-signal-1); background: var(--color-surface-3); }
  .diff-line--meta { color: var(--color-ink-3); }
  .diff-binary, .diff-truncated { margin: 0; padding: var(--space-3) var(--space-4); color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .diff-truncated { border-top: 1px solid var(--color-line-1); }
</style>
