<script lang="ts">
  import { setWorkTodo, type WorkTarget } from '$lib/api/work';
  const { kind, id }: { kind: WorkTarget; id: string } = $props();

  let busy = $state(false);
  let message = $state('');
  let failed = $state(false);

  async function add() {
    busy = true;
    message = '';
    failed = false;
    try {
      await setWorkTodo(kind, id, true);
      message = 'Added to your to-do list.';
    } catch (cause: unknown) {
      failed = true;
      message = cause instanceof Error ? cause.message : 'Unable to save to-do.';
    } finally {
      busy = false;
    }
  }
</script>

<div class="todo">
  <button type="button" disabled={busy} onclick={add}>Add to to-do list</button>
  {#if message}<span role={failed ? 'alert' : 'status'}>{message}</span>{/if}
</div>

<style>
  .todo { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
  button { padding: var(--space-2) var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); cursor: pointer; }
  span { font: var(--type-caption) var(--font-ui); }
</style>
