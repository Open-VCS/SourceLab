<script lang="ts">
  import { onMount, tick } from 'svelte';
  import UnrealGraphViewer from './UnrealGraphViewer.svelte';
  import UnrealMaterialInstance from './UnrealMaterialInstance.svelte';
  import UnrealSavedThumbnail from './UnrealSavedThumbnail.svelte';
  import UnrealTexturePreview from './UnrealTexturePreview.svelte';
  import UnrealWidgetTree from './UnrealWidgetTree.svelte';
  import type { FileResponse } from '$lib/api/lore';
  import { unrealDependencyLabel } from '$lib/repositories/unreal-dependencies';
  import { inspectUnrealPackage, type UnrealPreview, unrealPreviewByteLimit } from '$lib/api/unreal-preview';

  let { repoId, file }: { repoId: string; file: Pick<FileResponse, 'path' | 'revision' | 'size'> } = $props();
  let result = $state<UnrealPreview | null>(null);
  let error = $state('');
  let busy = $state(false);
  let active: AbortController | null = null;
  let retryButton: HTMLButtonElement | undefined;
  let resultHeading: HTMLHeadingElement | undefined;

  function cancel() {
    active?.abort();
    active = null;
    busy = false;
  }

  const tooLarge = $derived((file.size ?? 0) > unrealPreviewByteLimit);

  onMount(() => {
    void inspect();
    return cancel;
  });

  async function inspect() {
    if (busy || tooLarge) return;
    const controller = new AbortController();
    active = controller;
    busy = true;
    result = null;
    let focusResult = false;
    try {
      const value = await inspectUnrealPackage(repoId, file, controller.signal, false, true, true);
      if (active === controller) {
        focusResult = document.activeElement === retryButton;
        result = value;
        error = '';
      }
    } catch {
      if (active === controller)
        error = 'Could not inspect this editor package. It may use an unsupported format or exceed the preview budget. You can still download the original.';
    } finally {
      if (active === controller) cancel();
    }
    if (focusResult) {
      await tick();
      if (document.activeElement === document.body) resultHeading?.focus({ preventScroll: true });
    }
  }
</script>

<section aria-label="Unreal Engine Asset Inspector" class="metadata">
  {#if tooLarge}
    <p>This Unreal package exceeds the 4 MiB metadata preview limit.</p>
  {:else if busy}
    <p role="status">Inspecting pinned Unreal package…</p>
  {:else if result}
    <header>
      <h4 tabindex="-1" bind:this={resultHeading}>Unreal Engine Asset Inspector</h4>
    </header>
    {#if result.blueprint}
      <section aria-label="Blueprint preview" class="blueprint-preview">
        <h5>Blueprint · {result.blueprint.name}</h5>
        <UnrealSavedThumbnail name={result.blueprint.name} thumbnail={result.blueprint.thumbnail} bytes={result.thumbnailBytes} />
      </section>
    {/if}
    {#if result.texture}<UnrealTexturePreview texture={result.texture} bytes={result.thumbnailBytes} />{/if}
    <dl>
      <dt>Saved by</dt><dd>{result.savedBy ? `Unreal Engine ${result.savedBy}` : 'Not recorded in this package'}</dd>
      {#if result.packageName}<dt>Package</dt><dd><code>{result.packageName}</code></dd>{/if}
      <dt>Object version</dt><dd>{result.objectVersion}</dd>
      <dt>Names</dt><dd>{result.nameCount}</dd>
      <dt>Imports</dt><dd>{result.importCount}</dd>
      <dt>Exports</dt><dd>{result.exportCount}</dd>
    </dl>
    {#if result.widgetTree}<UnrealWidgetTree tree={result.widgetTree} />{/if}
    {#if result.graphs}<UnrealGraphViewer after={result.graphs} />{/if}
    {#if result.materialInstance}<UnrealMaterialInstance after={result.materialInstance} />{/if}
    <details>
      <summary>Recorded package dependencies ({result.dependencies.entries.length})</summary>
      {#if !result.dependencies.complete}<p>Only part of the dependency tables could be inspected.</p>{/if}
      {#if result.dependencies.entries.length === 0}<p>No supported package references found.</p>{/if}
      <ul>{#each result.dependencies.entries as entry (entry.path)}
        <li><code>{entry.path}</code> · {unrealDependencyLabel(entry)}</li>
      {/each}</ul>
    </details>
    <details>
      <summary>Imports ({result.importCount})</summary>
      {#if result.importCount > result.imports.length}<p>Showing the first {result.imports.length} entries.</p>{/if}
      <ul>{#each result.imports as entry}<li>{entry.name} · {entry.class}{entry.package ? ` · ${entry.package}` : ''}</li>{/each}</ul>
    </details>
    <details>
      <summary>Exports ({result.exportCount})</summary>
      {#if result.exportCount > result.exports.length}<p>Showing the first {result.exports.length} entries.</p>{/if}
      <ul>{#each result.exports as entry}<li>{entry.name} · {entry.class}</li>{/each}</ul>
    </details>
  {:else if error}
    <p role="status">{error}</p>
  {/if}
  {#if error && !tooLarge}
    <button type="button" bind:this={retryButton} aria-disabled={busy || undefined} onclick={inspect}>
      {busy ? 'Retrying inspection…' : 'Retry inspection'}
    </button>
  {/if}
</section>

<style>
  .metadata { display: grid; gap: var(--space-3); min-width: 0; overflow-wrap: anywhere; padding: var(--space-3) var(--space-4); }
  h4, h5, p, dl { margin: 0; }
  .blueprint-preview { display: grid; gap: var(--space-3); padding: var(--space-3); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); min-width: 0; }
  header { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--space-2); }
  dl { display: grid; grid-template-columns: minmax(5rem, max-content) minmax(0, 1fr); gap: var(--space-2); }
  dd { margin: 0; color: var(--color-ink-2); }
  button { justify-self: start; padding: var(--space-2) var(--space-3); font: inherit; color: var(--color-ink-1); background: var(--color-surface-2); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); }
  button[aria-disabled="true"] { opacity: .55; cursor: default; }
  summary { cursor: pointer; color: var(--color-ink-1); }
</style>
