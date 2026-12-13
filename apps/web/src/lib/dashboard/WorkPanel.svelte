<script lang="ts" generics="Item extends Record<'id', string>">
  import { type Snippet, untrack } from 'svelte';
  import Icon from '$lib/components/Icon.svelte';
  import WorkIcon from './WorkIcon.svelte';

  type Result = { items: Item[]; next_offset: number | null };

  let { id, title, fetchPage, row, filters, footer, empty, emptyDetail, timeline = false, queryKey }: {
    id: string;
    queryKey: string;
    title: string;
    fetchPage: (offset: number) => Promise<Result>;
    row: Snippet<[Item]>;
    filters?: Snippet;
    footer?: Snippet;
    empty: string;
    emptyDetail?: string;
    timeline?: boolean;
  } = $props();

  let items = $state<Item[]>([]);
  let nextOffset = $state<number | null>(null);
  let loading = $state(true);
  let failed = $state(false);

  let generation = 0;

  const load = async (offset = 0): Promise<void> => {
    const current = ++generation;
    if (offset === 0) { items = []; nextOffset = null; }
    loading = true;
    failed = false;
    try {
      const result = await fetchPage(offset);
      if (current !== generation) return;
      if (offset === 0) {
        items = result.items;
      } else {
        const seen = new Set(items.map((item) => item.id));
        items = [...items, ...result.items.filter((item) => !seen.has(item.id))];
      }
      nextOffset = result.next_offset;
    } catch {
      if (current === generation) failed = true;
    } finally {
      if (current === generation) loading = false;
    }
  };

  $effect(() => {
    if (!queryKey) return;
    untrack(() => { void load(); });
    return () => { generation++; };
  });
</script>

<section class="panel" aria-labelledby={id} aria-busy={loading}>
  <div class="panel-header">
    <h2 id={id}>{title}</h2>
    {#if timeline && filters}{@render filters()}{/if}
  </div>
  {#if !timeline && filters}{@render filters()}{/if}
  {#if items.length > 0}
    <ul class={timeline ? "timeline" : undefined}>
      {#each items as item (item.id)}
        <li>{@render row(item)}</li>
      {/each}
    </ul>
  {/if}
  {#if failed}
    <div class="message error" role="alert">
      <p>Could not load {title.toLowerCase()}.</p>
      <button type="button" onclick={() => void load(nextOffset ?? 0)}>Retry</button>
    </div>
  {:else if loading}
    <div class="message" role="status"><p>Loading {title.toLowerCase()}…</p></div>
  {:else if items.length === 0}
    <div class="message empty" class:has-detail={Boolean(emptyDetail)}>
      {#if emptyDetail}<span class="empty-mark"><WorkIcon kind="check" /></span>{/if}
      <div><p>{empty}</p>{#if emptyDetail}<p class="empty-detail">{emptyDetail}</p>{/if}</div>
    </div>
  {/if}
  {#if footer || (!failed && nextOffset !== null)}
    <div class="panel-footer">
      {#if !failed && nextOffset !== null}
        <button type="button" disabled={loading} onclick={() => void load(nextOffset ?? 0)}>
          Load more <Icon name="chevron-down" />
        </button>
      {/if}
      {#if footer}<div class="footer-link">{@render footer()}</div>{/if}
    </div>
  {/if}
</section>

<style>
  .panel { min-width: 0; padding: var(--space-3) var(--space-4); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  .panel-header { border-bottom: var(--border-width) solid var(--color-line-1); padding-bottom: 12px; margin-bottom: 6px; display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: var(--space-2); min-height: 30px; }
  h2 { margin: 0; font: 700 16px/1.4 var(--font-ui); }
  ul { list-style: none; padding: 0; margin: 0; }
  li + li { border-top: var(--border-width) solid var(--color-line-1); }
  .timeline { margin-top: var(--space-2); }
  .timeline li + li { border-top: 0; }
  .message { display: flex; gap: var(--space-3); align-items: center; padding: var(--space-3) 0; color: var(--color-ink-2); font: var(--type-meta) var(--font-ui); }
  .message p { margin: 0; }
  .empty.has-detail { min-height: 90px; padding-left: var(--space-2); }
  .has-detail p:first-child { color: var(--color-ink-1); font-weight: 650; }
  .empty p.empty-detail { margin-top: var(--space-1); }
  .empty-mark { display: grid; place-items: center; width: 42px; height: 42px; flex: none; border-radius: 100%; border: var(--border-width) solid var(--color-signal-1); background: var(--color-signal-subtle); color: var(--color-signal-1); font-size: 23px; }
  .error { color: var(--color-status-error); }
  .panel-footer { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-3); margin-top: var(--space-2); font: 500 var(--type-meta) var(--font-ui); }
  .footer-link { margin-left: auto; }
  .panel-footer:has(.footer-link:empty):not(:has(button)) { display: none; }
  button { display: inline-flex; align-items: center; gap: var(--space-1); min-height: 30px; padding: var(--space-1) var(--space-2); color: var(--color-ink-1); background: var(--color-surface-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); cursor: pointer; }
  button:not(:disabled):hover { background: var(--color-surface-3); }
  button:disabled { opacity: .65; cursor: progress; }
  @media (max-width: 480px) { .panel { padding: var(--space-2) var(--space-3); } }
</style>
