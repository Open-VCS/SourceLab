<script lang="ts">
  import UnrealGraphViewer from './UnrealGraphViewer.svelte';
  import UnrealMaterialInstance from './UnrealMaterialInstance.svelte';
  import { inspectUnrealPackage, type UnrealPreview } from '$lib/api/unreal-preview';
  import { compareUnrealProperties, type UnrealPropertyChange } from '$lib/repositories/unreal-properties';
  import { compareUnrealNodeConflicts } from '$lib/repositories/unreal-node-conflicts';
  import type { PinnedAssetSides } from '$lib/repositories/asset-comparison';
  import {
    compareUnrealDependencies, type UnrealDependencyChange, unrealDependencyLabel,
  } from '$lib/repositories/unreal-dependencies';

  let { sides, expanded, onToggle, automatic = false, conflictFile = false, ancestorRevision }: {
    sides: PinnedAssetSides; expanded: boolean; onToggle?: () => void; automatic?: boolean;
    conflictFile?: boolean; ancestorRevision?: string;
  } = $props();
  let hidden = $state(false);
  const showing = $derived(expanded && !hidden);
  let changes = $state<UnrealDependencyChange[]>();
  let propertyChanges = $state<UnrealPropertyChange[]>();
  let snapshots = $state.raw<{ before?: UnrealPreview; after?: UnrealPreview }>();
  let pending = $state(false);
  let ancestor = $state.raw<UnrealPreview>();
  let ancestorPending = $state(false);
  const nodeConflicts = $derived(ancestor?.graphs && snapshots?.before?.graphs && snapshots?.after?.graphs
    ? compareUnrealNodeConflicts(ancestor.graphs, snapshots.before.graphs, snapshots.after.graphs) : undefined);
  const count = $derived(nodeConflicts ? [...nodeConflicts.values()].reduce((total, graph) => total + graph.size, 0) : 0);

  $effect(() => {
    const revision = ancestorRevision;
    ancestor = undefined;
    ancestorPending = false;
    if (!showing || !conflictFile || !revision || !sides.before || !snapshots?.before?.graphs?.entries.length ||
      !snapshots?.after?.graphs?.entries.length) return;
    const controller = new AbortController();
    ancestorPending = true;
    void inspectUnrealPackage(sides.repoId, { path: sides.before.path, revision }, controller.signal, true, true)
      .then((value) => { if (!controller.signal.aborted) ancestor = value; })
      .catch(() => {})
      .finally(() => { if (!controller.signal.aborted) ancestorPending = false; });
    return () => controller.abort();
  });
  let error = $state('');
  let request: AbortController | undefined;

  function reset() {
    request?.abort();
    request = undefined;
    changes = undefined;
    propertyChanges = undefined;
    snapshots = undefined;
    pending = false;
    error = '';
  }

  $effect(() => {
    if (!showing) return;
    void load();
    return reset;
  });

  async function load() {
    reset();
    const controller = new AbortController();
    request = controller;
    pending = true;
    try {
      // Sequential transfers keep at most one Lore hydration and WASM worker
      // active per panel; no missing or forbidden response is treated as empty.
      const before = sides.before && await inspectUnrealPackage(sides.repoId, sides.before, controller.signal, true, true);
      const after = sides.after && await inspectUnrealPackage(sides.repoId, sides.after, controller.signal, true, true);
      if (request !== controller) return;
      snapshots = { before, after };
      changes = compareUnrealDependencies(before?.dependencies, after?.dependencies);
      propertyChanges = compareUnrealProperties(before?.properties, after?.properties);
    } catch {
      if (request === controller) error = 'Could not read both requested Unreal package revisions. One may be unavailable or unsupported.';
    } finally {
      if (request === controller) {
        request = undefined;
        pending = false;
      }
    }
  }
</script>

{#if !automatic || expanded}
<section class="comparison" aria-label="Unreal package comparison">
  {#if !automatic}
    <button type="button" aria-expanded={expanded} onclick={onToggle}>{expanded ? 'Close Unreal comparison' : 'Compare Unreal asset'}</button>
  {:else if expanded}
    <button type="button" aria-expanded={showing} onclick={() => { hidden = !hidden; }}>{hidden ? 'Show Unreal comparison' : 'Hide Unreal comparison'}</button>
  {/if}
  {#if showing}
    <p class="pins">
      {#if sides.before}Before <code title={sides.before.revision}>{sides.before.revision.slice(0, 12)}</code>{/if}
      {#if sides.before && sides.after} · {/if}
      {#if sides.after}After <code title={sides.after.revision}>{sides.after.revision.slice(0, 12)}</code>{/if}
    </p>
    {#if conflictFile && !pending}
      {#if ancestorPending}
        <p role="status">Comparing both Blueprint graphs with their common ancestor…</p>
      {:else if count}
        <p role="status" class="node-conflicts"><strong>{count} {count === 1 ? 'node has' : 'nodes have'} conflicting graph edits.</strong>
          The highlighted fields changed differently on both branches. Other package conflicts may remain.</p>
      {:else}
        <p role="status">Lore found a file conflict, but no conflicting node edits could be verified from the decoded graph data.</p>
      {/if}
    {/if}
    {#if error}
      <p role="status">{error}</p>
      <button type="button" onclick={load}>Retry comparison</button>
    {:else if pending || !snapshots}
      <p role="status">Reading pinned Unreal package revisions…</p>
    {:else}
      {#if snapshots?.before?.graphs || snapshots?.after?.graphs}
        <UnrealGraphViewer comparison before={snapshots?.before?.graphs} after={snapshots?.after?.graphs}
          beforeMissing={!sides.before} afterMissing={!sides.after} {nodeConflicts} conflictReview={conflictFile} />
      {/if}
      {#if snapshots?.before?.materialInstance || snapshots?.after?.materialInstance}
        <UnrealMaterialInstance comparison before={snapshots?.before?.materialInstance} after={snapshots?.after?.materialInstance}
          beforeMissing={!sides.before} afterMissing={!sides.after} />
      {/if}
      <h4>Recorded package dependencies</h4>
      <p>Shows package imports and soft references recorded in these headers.</p>
      {#if !changes}
        <p role="status">At least one dependency table could not be read completely. No dependency diff is shown.</p>
      {:else if changes.length === 0}
        <p role="status">No recorded dependency changes.</p>
      {:else}
        <ul aria-label="Dependency changes">
          {#each changes as change (change.path)}
            <li>
              <span class="kind">{!change.before ? 'Added' : !change.after ? 'Removed' : 'Changed'}</span>
              <code>{change.path}</code>
              <span class="detail">{unrealDependencyLabel(change.before)} → {unrealDependencyLabel(change.after)}</span>
            </li>
          {/each}
        </ul>
      {/if}
      <h4>Selected serialized properties</h4>
      <p>Supported scalar fields and object references only. Graph and material overrides are shown separately when supported. Nested values and inherited defaults are not included here.</p>
      {#if !propertyChanges}
        <p role="status">At least one package could not be fully inspected for supported scalar fields. No property diff is shown.</p>
      {:else if propertyChanges.length === 0}
        <p role="status">No changes in supported scalar fields.</p>
      {:else}
        <ul aria-label="Property changes">
          {#each propertyChanges as change (change.key)}
            <li>
              <span class="kind">{!change.before ? 'After only' : !change.after ? 'Before only' : 'Changed'}</span>
              <code>{change.field.object}{change.field.row === null ? '' : ` / ${change.field.row}`} · {change.field.name}</code>
              <span class="detail">{change.field.class}</span>
              <span class="detail"><strong>Before:</strong> {change.before ? `${change.before.kind}: ${JSON.stringify(change.before.value)}` : 'No supported value'}</span>
              <span class="detail"><strong>After:</strong> {change.after ? `${change.after.kind}: ${JSON.stringify(change.after.value)}` : 'No supported value'}</span>
            </li>
          {/each}
        </ul>
      {/if}
    {/if}
  {/if}
</section>
{/if}

<style>
  .node-conflicts { color: var(--color-status-error); }
  .comparison { display: grid; gap: var(--space-2); padding: var(--space-3) var(--space-4); min-width: 0; overflow-wrap: anywhere; }
  button { justify-self: start; padding: var(--space-2) var(--space-3); font: inherit; color: var(--color-ink-1); background: var(--color-surface-2); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); }
  h4, p, ul { margin: 0; }
  ul { list-style: none; padding: 0; max-height: 24rem; overflow: auto; }
  li { display: grid; grid-template-columns: 5.2rem minmax(0, 1fr); gap: var(--space-1) var(--space-2); padding-block: var(--space-2); border-top: var(--border-width) solid var(--color-line-1); }
  .pins, .kind, .detail { color: var(--color-ink-2); font-size: 0.875em; }
  .detail { grid-column: 2; }
</style>
