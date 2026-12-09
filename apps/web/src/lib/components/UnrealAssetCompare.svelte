<script lang="ts">
  import { onDestroy } from 'svelte';
  import { inspectUnrealPackage } from '$lib/api/unreal-preview';
  import { compareUnrealProperties, type UnrealPropertyChange } from '$lib/repositories/unreal-properties';
  import type { PinnedAssetSides } from '$lib/repositories/asset-comparison';
  import {
    compareUnrealDependencies, type UnrealDependencyChange, unrealDependencyLabel,
  } from '$lib/repositories/unreal-dependencies';

  let { sides, expanded, onToggle }: { sides: PinnedAssetSides; expanded: boolean; onToggle: () => void } = $props();
  let changes = $state<UnrealDependencyChange[]>();
  let propertyChanges = $state<UnrealPropertyChange[]>();
  let pending = $state(false);
  let error = $state('');
  let request: AbortController | undefined;

  function reset() {
    request?.abort();
    request = undefined;
    changes = undefined;
    propertyChanges = undefined;
    pending = false;
    error = '';
  }

  onDestroy(reset);

  $effect(() => {
    if (!expanded) reset();
  });

  async function toggle() {
    const open = !expanded;
    onToggle();
    if (!open) {
      reset();
      return;
    }
    reset();
    const controller = new AbortController();
    request = controller;
    pending = true;
    try {
      // Sequential transfers keep at most one Lore hydration and WASM worker
      // active per panel; no missing or forbidden response is treated as empty.
      const before = sides.before && await inspectUnrealPackage(sides.repoId, sides.before, controller.signal, true);
      const after = sides.after && await inspectUnrealPackage(sides.repoId, sides.after, controller.signal, true);
      if (request !== controller) return;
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

<section class="comparison" aria-label="Unreal package comparison">
  <button type="button" aria-expanded={expanded} onclick={toggle}>{expanded ? 'Close Unreal comparison' : 'Compare Unreal dependencies and properties'}</button>
  {#if expanded}
    <p class="pins">
      {#if sides.before}Before <code title={sides.before.revision}>{sides.before.revision.slice(0, 12)}</code>{/if}
      {#if sides.before && sides.after} · {/if}
      {#if sides.after}After <code title={sides.after.revision}>{sides.after.revision.slice(0, 12)}</code>{/if}
    </p>
    {#if pending}
      <p role="status">Reading pinned Unreal package revisions…</p>
    {:else if error}
      <p role="status">{error}</p>
    {:else}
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
      <p>Supported scalar fields and object references only. This does not compare graphs, nested values, or inherited defaults.</p>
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

<style>
  .comparison { display: grid; gap: var(--space-2); padding: var(--space-3) var(--space-4); min-width: 0; overflow-wrap: anywhere; }
  button { justify-self: start; padding: var(--space-2) var(--space-3); font: inherit; color: var(--color-ink-1); background: var(--color-surface-2); border: 1px solid var(--color-line-1); border-radius: var(--radius-control); }
  h4, p, ul { margin: 0; }
  ul { list-style: none; padding: 0; max-height: 24rem; overflow: auto; }
  li { display: grid; grid-template-columns: 5.2rem minmax(0, 1fr); gap: var(--space-1) var(--space-2); padding-block: var(--space-2); border-top: 1px solid var(--color-line-1); }
  .pins, .kind, .detail { color: var(--color-ink-2); font-size: 0.875em; }
  .detail { grid-column: 2; }
</style>
