<script lang="ts">
  import { onDestroy, type Snippet } from 'svelte';
  import type { PullConflictReport } from '$lib/api/pull-conflicts';
  import type { CompareFile, CompareResponse } from '$lib/api/lore';
  import { previewPlugins } from '$lib/preview-plugins.svelte';
  import { glbSides, mediaSides, rasterSides, unrealSides } from '$lib/repositories/asset-comparison';
  import GLBAssetCompare from './GLBAssetCompare.svelte';
  import MediaAssetCompare from './MediaAssetCompare.svelte';
  import RasterAssetCompare from './RasterAssetCompare.svelte';
  import UnrealAssetCompare from './UnrealAssetCompare.svelte';
  import { type PatchLine, type ReviewSide, reviewPatchLines, splitReviewRows } from '$lib/repositories/review-patch';

  import type { DiffSyntax } from '$lib/repositories/syntax-highlight';
  import { syntaxLanguageForPath } from '$lib/repositories/syntax-language';
  import SyntaxTokens from './SyntaxTokens.svelte';

  type Props = {
    files: readonly CompareFile[];
    assetComparison?: CompareResponse;
    chooseLine?: (path: string, side: ReviewSide, line: number, end: number) => void;
    afterLine?: Snippet<[string, PatchLine]>;
    layout?: 'unified' | 'split';
    fileId?: (path: string) => string;
    fileAction?: Snippet<[string]>;
    autoUnreal?: boolean;
    selectedUnreal?: string;
    conflictReport?: PullConflictReport;
  };
  let { files, assetComparison, chooseLine, afterLine, layout = 'unified', fileId, fileAction, autoUnreal = false, selectedUnreal, conflictReport }: Props = $props();

  const verifiedConflicts = $derived(conflictReport?.state === 'conflicting' &&
    conflictReport.base_revision === assetComparison?.base && conflictReport.head_revision === assetComparison.head ? conflictReport : undefined);
  const patches = $derived(files.map((file) => file.binary ? { lines: [], total: 0 } : reviewPatchLines(file)));
  let highlighted = $state.raw<DiffSyntax>();
  $effect(() => {
    const current = files.map((file, index) => ({ path: file.path, lines: patches[index]?.lines ?? [] }));
    let active = true;
    highlighted = undefined;
    if (current.some((file) => file.lines.length && syntaxLanguageForPath(file.path))) {
      void import('$lib/repositories/syntax-highlight').then(({ highlightDiff }) => {
        if (active) highlighted = highlightDiff(current);
      }).catch(() => {});
    }
    return () => { active = false; };
  });

  let activeGeometry = $state<string>();
  let activeUnreal = $state<string>();

  let visibleUnreal = $state<string>();
  let observer: IntersectionObserver | undefined;
  const observed = new Map<Element, string>();
  const visible = new Set<Element>();

  $effect(() => {
    const selected = selectedUnreal;
    if (selected && [...visible].some((element) => observed.get(element) === selected)) visibleUnreal = selected;
  });

  function updateVisibleUnreal() {
    if (selectedUnreal && [...visible].some((element) => observed.get(element) === selectedUnreal)) {
      visibleUnreal = selectedUnreal;
      return;
    }
    // Keep a preview mounted while any part of its file is visible, so
    // scrolling within a long graph doesn't restart the native reads.
    if ([...visible].some((element) => observed.get(element) === visibleUnreal)) return;
    let first: Element | undefined;
    for (const element of visible) {
      if (!first || (first.compareDocumentPosition(element) & Node.DOCUMENT_POSITION_PRECEDING)) first = element;
    }
    visibleUnreal = first && observed.get(first);
  }

  function observeUnreal(element: HTMLElement, path: string | undefined) {
    function update(next: string | undefined) {
      if (next === observed.get(element)) return;
      if (!next) {
        observer?.unobserve(element);
        observed.delete(element);
        visible.delete(element);
        updateVisibleUnreal();
        return;
      }
      observer ??= new IntersectionObserver((entries) => {
        for (const entry of entries) {
          if (!observed.has(entry.target)) continue;
          if (entry.isIntersecting) visible.add(entry.target);
          else visible.delete(entry.target);
        }
        updateVisibleUnreal();
      });
      observed.set(element, next);
      observer.observe(element);
    }
    update(path);
    return { update, destroy: () => update(undefined) };
  }

  onDestroy(() => observer?.disconnect());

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

{#snippet diffLine(path: string, line: PatchLine, lines: PatchLine[], sides: readonly ReviewSide[])}
  {@const side = sides.length === 1 ? sides[0] : undefined}
  <div class="diff-line diff-line--{line.kind}">
    {#each sides as side (side)}
      {@const number = line[side]}
      {#if number && chooseLine}
        <button class="diff-number" type="button" data-review-side={side} data-review-line={number}
          aria-label={`Comment on ${path}, ${side === 'base' ? 'old' : 'new'} line ${number}`}
          onclick={() => chooseLine?.(path, side, number, rangeEnd(lines, line, side))}>{number}</button>
      {:else}<span aria-hidden="true" class="diff-number">{number ?? ''}</span>{/if}
    {/each}
    <span class="diff-marker" aria-hidden="true">{marker(line.kind)}</span><code><SyntaxTokens text={line.text} tokens={side ? highlighted?.[side].get(line) : highlighted?.head.get(line) ?? highlighted?.base.get(line)} /></code>
  </div>
{/snippet}

{#snippet inline(path: string, line: PatchLine)}
  {#if afterLine && (line.base || line.head)}{@render afterLine(path, line)}{/if}
{/snippet}

{#if assetComparison?.files_omitted}
  <p class="diff-notice" role="status">
    Showing {files.length} of {assetComparison.files_changed} changed files because of this instance’s web diff file limit.
  </p>
{/if}
{#if files.length === 0 && !assetComparison?.files_omitted}
  <p class="diff-empty" role="status">No changes between these revisions.</p>
{:else}
  <div class="diff-files">
    {#each files as file, fileIndex (file.path)}
      {@const images = previewPlugins.visible('raster') ? rasterSides(file, assetComparison) : undefined}
      {@const media = previewPlugins.visible('media') ? mediaSides(file, assetComparison) : undefined}
      {@const geometry = previewPlugins.visible('glb') ? glbSides(file, assetComparison) : undefined}
      {@const unreal = previewPlugins.visible('unreal') ? unrealSides(file, assetComparison) : undefined}
      {@const conflicted = verifiedConflicts?.paths.includes(file.path) ?? false}
      {@const ancestorRevision = verifiedConflicts?.graph_paths?.includes(file.path) ? verifiedConflicts.ancestor_revision : undefined}
      <section class="diff-file" aria-label={file.path} id={fileId?.(file.path)} tabindex="-1" use:observeUnreal={autoUnreal && unreal ? file.path : undefined}>
        <header class="diff-file-header">
          <span class="diff-path">{file.path}</span>
          {#if conflicted}<span class="conflict-tag">Merge conflict</span>{/if}
          <span class="diff-action diff-action--{file.action}">{file.action}</span>
          <span class="diff-counts">
            {#if !file.binary}
              <span class="diff-additions">+{file.additions}</span>
              <span class="diff-deletions">−{file.deletions}</span>
            {:else}
              <span>binary</span>
            {/if}
          </span>
          {#if fileAction}{@render fileAction(file.path)}{/if}
        </header>
        {#if images}
          {#key JSON.stringify(images)}
            <RasterAssetCompare {images} />
          {/key}
        {/if}
        {#if media}
          {#key JSON.stringify(media)}
            <MediaAssetCompare {media} />
          {/key}
        {/if}
        {#if geometry}
          {#key JSON.stringify(geometry)}
            <GLBAssetCompare {geometry} expanded={activeGeometry === file.path}
              onToggle={() => { activeGeometry = activeGeometry === file.path ? undefined : file.path; }} />
          {/key}
        {/if}
        {#if unreal}
          {#key JSON.stringify(unreal)}
            <UnrealAssetCompare sides={unreal} conflictFile={conflicted} {ancestorRevision} automatic={autoUnreal} expanded={(autoUnreal ? visibleUnreal : activeUnreal) === file.path}
              onToggle={() => { activeUnreal = activeUnreal === file.path ? undefined : file.path; }} />
          {/key}
        {/if}
        {#if file.binary && !images && !media && !geometry && !unreal}
          <p class="diff-binary">{conflicted && /\.(uasset|umap)$/i.test(file.path)
            ? 'Lore reports an asset conflict. Node comparison needs the Unreal Engine Asset Inspector enabled.'
            : 'Binary file changed; no textual diff.'}</p>
        {:else if file.patch_omitted}
          <p class="diff-truncated" role="status">
            {file.patch_omitted === 'file_bytes'
              ? 'Text patch omitted: this file exceeds the instance’s web diff patch size limit.'
              : 'Text patch omitted: this file does not fit the instance’s web diff line limit.'}
          </p>
        {:else if !file.binary}
          {@const patch = patches[fileIndex] ?? { lines: [], total: 0 }}
          <div class="diff-body syntax-code" class:diff-body--split={layout === 'split'}>
            {#if layout === 'split'}
              <div class="diff-pair diff-pair--headings">
                <span>Before</span><span>After</span>
              </div>
              {#each splitReviewRows(patch.lines) as row, index (index)}
                {#if row.kind === 'shared'}
                  {@render diffLine(file.path, row.line, patch.lines, [])}
                {:else}
                  <div class="diff-pair">
                    <div class="diff-pane diff-pane--base">
                      {#if row.base}{@render diffLine(file.path, row.base, patch.lines, ['base'])}{/if}
                    </div>
                    <div class="diff-pane">
                      {#if row.head}{@render diffLine(file.path, row.head, patch.lines, ['head'])}{/if}
                    </div>
                  </div>
                  {#if row.base}{@render inline(file.path, row.base)}{/if}
                  {#if row.head && row.head !== row.base}{@render inline(file.path, row.head)}{/if}
                {/if}
              {/each}
            {:else}
              {#each patch.lines as line, index (index)}
                {@render diffLine(file.path, line, patch.lines, file.review_hunks ? ['base', 'head'] : [])}
                {@render inline(file.path, line)}
              {/each}
            {/if}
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
  .diff-notice { margin-top: var(--space-5); padding: var(--space-3) var(--space-4); border: var(--border-width) solid var(--color-line-2);
    border-radius: var(--radius-panel); color: var(--color-ink-2); background: var(--color-surface-2); font: var(--type-body) var(--font-ui); }
  .diff-files { display: grid; gap: var(--space-5); margin-top: var(--space-5); }
  .diff-file:target { border-color: var(--color-signal-1); }
  .diff-file { min-width: 0; scroll-margin-top: var(--space-4); overflow: hidden; border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-2); }
  .conflict-tag { color: var(--color-status-error); font-weight: 650; }
  .diff-file-header { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-3); padding: var(--space-3) var(--space-4); border-bottom: var(--border-width) solid var(--color-line-1); background: var(--color-surface-1); }
  .diff-path { min-width: 0; overflow-wrap: anywhere; color: var(--color-ink-1); font: var(--type-code) var(--font-mono); }
  .diff-action { border-radius: 999px; padding: 0 var(--space-2); color: var(--color-ink-2); background: var(--color-surface-3); font: var(--type-caption) var(--font-ui); text-transform: uppercase; letter-spacing: 0.04em; }
  .diff-action--add { color: var(--color-diff-add); }
  .diff-action--delete { color: var(--color-status-error); }
  .diff-counts { display: flex; gap: var(--space-2); margin-left: auto; font: var(--type-caption) var(--font-mono); }
  .diff-additions { color: var(--color-diff-add); }
  .diff-deletions { color: var(--color-status-error); }
  .diff-body { max-height: 60vh; overflow: auto; padding: var(--space-2) 0; background: var(--color-surface-2); font: var(--type-code) var(--font-mono); }
  .diff-pair { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .diff-pair--headings { background: var(--color-surface-1); border-bottom: var(--border-width) solid var(--color-line-2); }
  .diff-pair--headings span { padding: var(--space-2); color: var(--color-ink-2); }
  .diff-pane { min-width: 0; display: flex; }
  .diff-pane--base, .diff-pair--headings span:first-child { border-inline-end: var(--border-width) solid var(--color-line-2); }
  .diff-line { display: flex; min-height: 1.6em; white-space: pre; }
  .diff-line code { display: block; padding-right: var(--space-4); }
  .diff-number { width: 4.5em; flex: 0 0 4.5em; text-align: end; padding-inline: var(--space-1); color: var(--color-ink-2); }
  .diff-pane .diff-line { width: 100%; min-width: 0; }
  .diff-body--split .diff-line { white-space: pre-wrap; }
  .diff-body--split .diff-line code { min-width: 0; overflow-wrap: anywhere; padding-right: var(--space-2); }
  .diff-body--split .diff-number { width: 3.6em; flex-basis: 3.6em; }
  button.diff-number { border: 0; background: none; font: inherit; cursor: pointer; }
  button.diff-number:hover, button.diff-number:focus-visible { background: var(--color-surface-selected); color: var(--color-signal-1); }
  .diff-marker { width: 2.2em; flex: 0 0 2.2em; color: var(--color-ink-3); text-align: center; user-select: none; }
  .diff-line--add { background: color-mix(in srgb, var(--color-diff-add) 14%, transparent); }
  .diff-line--delete { background: color-mix(in srgb, var(--color-status-error) 14%, transparent); }
  .diff-line--add .diff-marker { color: var(--color-diff-add); }
  .diff-line--delete .diff-marker { color: var(--color-status-error); }
  .diff-line--hunk { color: var(--color-signal-1); background: var(--color-surface-3); }
  .diff-line--meta { color: var(--color-ink-3); }
  .diff-binary, .diff-truncated { margin: 0; padding: var(--space-3) var(--space-4); color: var(--color-ink-3); font: var(--type-caption) var(--font-ui); }
  .diff-truncated { border-top: var(--border-width) solid var(--color-line-1); }
</style>
