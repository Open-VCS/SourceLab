<script lang="ts">
  import type { UnrealWidget, UnrealWidgetTree } from '$lib/repositories/unreal-widgets';

  let { tree }: { tree: UnrealWidgetTree } = $props();
  const byParent = $derived.by(() => {
    const groups = new Map<number | null, UnrealWidget[]>();
    for (const widget of tree.entries) {
      const siblings = groups.get(widget.parent);
      if (siblings) siblings.push(widget);
      else groups.set(widget.parent, [widget]);
    }
    return groups;
  });
</script>

<section aria-label="UMG widget hierarchy">
  <details open>
    <summary>UMG widget hierarchy ({tree.entries.length})</summary>
    <p>Authored widgets and their recorded slot order. This is not a rendered Designer layout.</p>
    {#if !tree.complete}<p role="status">Only part of the hierarchy could be read. Unlisted widgets may still exist.</p>{/if}
    {@render widgets(null)}
  </details>
</section>

{#snippet widgets(parent: number | null)}
  {@const children = byParent.get(parent)}
  {#if children}
    <ul>
      {#each children as widget (widget.id)}
        <li>
          <div class="widget">
            <strong>{widget.name}</strong>
            <code>{widget.class}</code>
            {#if widget.slotClass}<span>Slot: {widget.slotClass}</span>{/if}
          </div>
          {@render widgets(widget.id)}
        </li>
      {/each}
    </ul>
  {/if}
{/snippet}

<style>
  section { min-width: 0; border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); padding: var(--space-3); }
  summary { color: var(--color-ink-1); cursor: pointer; font-weight: 600; }
  p { margin: var(--space-2) 0; color: var(--color-ink-2); }
  ul { margin: 0; padding-inline-start: min(var(--space-4), 3vw); }
  li { margin-block: var(--space-1); }
  .widget { display: flex; flex-wrap: wrap; gap: var(--space-1) var(--space-2); overflow-wrap: anywhere; }
  code, span { color: var(--color-ink-2); }
</style>
