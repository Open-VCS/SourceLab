<script lang="ts">
  import { compareMaterialInstances, materialParameterKey, type UnrealMaterialInstance } from '$lib/repositories/unreal-material-instance';
  let { before, after, comparison = false, beforeMissing = false, afterMissing = false }: {
    before?: UnrealMaterialInstance; after?: UnrealMaterialInstance; comparison?: boolean; beforeMissing?: boolean; afterMissing?: boolean;
  } = $props();
  const comparable = $derived((beforeMissing || before?.complete === true) && (afterMissing || after?.complete === true));
  const changes = $derived(comparable ? compareMaterialInstances(before, after) : undefined);
</script>

<section class="instance" aria-label="Unreal material instance overrides">
  <h4>Authored material overrides</h4>
  <p>Values saved directly in this instance. Inherited effective values are not evaluated.</p>
  {#if comparison}
    <p>Parent material: <code>{before?.parent ?? (beforeMissing ? 'No revision' : 'Not recovered')}</code> → <code>{after?.parent ?? (afterMissing ? 'No revision' : 'Not recovered')}</code></p>
    {#if !changes}<p role="status">At least one revision could not be fully decoded, so no override diff is shown.</p>
    {:else if changes.length === 0}<p role="status">No changes to the supported overrides.</p>
    {:else}
      <ul aria-label="Changed material overrides">
        {#each changes as change (change.key)}
          <li><strong>{change.entry.name}</strong> · {change.entry.kind} · {change.entry.association} ({change.entry.index})
            <span><code>{change.before ?? 'No override'}</code> → <code>{change.after ?? 'No override'}</code></span>
          </li>
        {/each}
      </ul>
    {/if}
  {:else if after}
    {#if after.parent}<p>Parent material: <code>{after.parent}</code></p>{/if}
    {#if !after.complete}<p role="status">Only the decoded overrides are shown.</p>{/if}
    {#if after.parameters.length === 0}<p>No supported overrides recovered.</p>{:else}
      <ul aria-label="Saved material overrides">
        {#each after.parameters as field (materialParameterKey(field))}
          <li><strong>{field.name}</strong> · {field.kind} · {field.association} ({field.index}) <span><code>{field.value}</code></span></li>
        {/each}
      </ul>
    {/if}
  {/if}
</section>

<style>
  .instance { display: grid; gap: var(--space-2); min-width: 0; overflow-wrap: anywhere; }
  h4, p, ul { margin: 0; }
  ul { padding-inline-start: var(--space-5); max-height: 20rem; overflow: auto; }
  span { display: block; color: var(--color-ink-2); }
</style>
