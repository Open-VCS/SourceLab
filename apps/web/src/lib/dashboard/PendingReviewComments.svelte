<script lang="ts">
  import type { ReviewDraft } from '$lib/api/review-threads';

  let { items, base, head, canSave, busy, issue, reload, edit, discard, publish }: {
    items: ReviewDraft[];
    base: string;
    head: string;
    canSave: boolean;
    busy: boolean;
    issue: string;
    reload: () => Promise<void>;
    edit: (item: ReviewDraft, body: string) => Promise<boolean>;
    discard: (id: string) => Promise<boolean>;
    publish: (items: ReviewDraft[]) => Promise<boolean>;
  } = $props();
  let editing = $state<string>();
  let editBody = $state('');
  const current = (item: ReviewDraft) => item.base_revision === base && item.head_revision === head;
  const ready = $derived(items.filter(current));
  const editingCurrent = $derived(ready.some(({ id }) => id === editing));

  async function save(event: SubmitEvent, item: ReviewDraft) {
    event.preventDefault();
    if (!editBody.trim() || busy) return;
    if (await edit(item, editBody)) editing = undefined;
  }
</script>

{#if items.length || issue || canSave}
  <section id="pending-inline-review" tabindex="-1" class="pending" aria-labelledby="pending-review-title">
    <h3 id="pending-review-title">Pending inline comments <span>{items.length}</span></h3>
    <p>Only you can see these until you publish them. Publishing comments does not approve the pull request or request changes.</p>
    {#if issue}
      <p class="error" role="alert">{issue}</p>
      <button type="button" disabled={busy} onclick={() => void reload()}>Reload pending comments</button>
    {/if}
    {#if !items.length && !issue}<p>No pending comments. Use Save pending comment on a diff line to start.</p>{/if}
    {#if items.length}
      <ul>
        {#each items as item (item.id)}
          {@const isCurrent = current(item)}
          <li>
            <div class="item-header">
              <code>{item.anchor.path}</code>
              <span>{item.anchor.side === 'base' ? 'Old' : 'New'} {item.anchor.start_line === item.anchor.end_line
                ? `line ${item.anchor.start_line}` : `lines ${item.anchor.start_line}–${item.anchor.end_line}`}</span>
              {#if !isCurrent}<strong>Older revision</strong>{/if}
            </div>
            {#if editing === item.id && isCurrent && canSave}
              <form onsubmit={(event) => void save(event, item)}>
                <label>Pending comment <textarea bind:value={editBody} required rows="3" maxlength="16384" disabled={busy}></textarea></label>
                <div class="actions">
                  <button type="button" disabled={busy} onclick={() => { editing = undefined; }}>Cancel editing</button>
                  <button type="submit" disabled={busy || !editBody.trim()}>Save edit</button>
                </div>
              </form>
            {:else}
              <p class="draft-body">{item.body}</p>
              {#if !isCurrent}<p>Copy this comment before discarding it if you want to place it on the current diff.</p>{/if}
              <div class="actions">
                {#if isCurrent && canSave}
                  <button type="button" disabled={busy} onclick={() => { editing = item.id; editBody = item.body; }}>Edit pending comment</button>
                {/if}
                <button type="button" disabled={busy} onclick={() => void discard(item.id)}>Discard pending comment</button>
              </div>
            {/if}
          </li>
        {/each}
      </ul>
      {#if ready.length && canSave}
        <button class="primary" type="button" disabled={busy || editingCurrent} onclick={() => void publish(ready)}>
          Publish {ready.length} pending {ready.length === 1 ? 'comment' : 'comments'}
        </button>
      {/if}
    {/if}
  </section>
{/if}

<style>
  .pending { min-width: 0; padding: var(--space-3); margin-block: var(--space-3); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-1); }
  h3 { margin: 0; font: 650 var(--type-subheading) var(--font-ui); }
  h3 span { padding: 0 var(--space-2); border-radius: var(--radius-pill); background: var(--color-surface-2); }
  p { color: var(--color-ink-2); margin: var(--space-2) 0; }
  .error { color: var(--color-status-error); }
  ul { list-style-type: none; display: grid; gap: var(--space-2); margin: var(--space-3) 0; padding: 0; }
  li { min-width: 0; border: 1px solid var(--color-line-1); border-radius: var(--radius-control); padding: var(--space-2); }
  .draft-body { white-space: pre-wrap; overflow-wrap: anywhere; color: var(--color-ink-1); }
  .actions, .item-header { display: flex; flex-wrap: wrap; gap: var(--space-2); align-items: center; }
  .item-header { overflow-wrap: anywhere; font: var(--type-caption) var(--font-ui); }
  .item-header strong { color: var(--color-status-attention); }
  label { display: grid; margin: var(--space-2) 0; gap: var(--space-1); }
  textarea { box-sizing: border-box; max-width: 100%; color: var(--color-ink-1); background: var(--color-surface-2); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); font: inherit; }
  .primary { color: var(--color-signal-1); background: var(--color-surface-selected); }
</style>
