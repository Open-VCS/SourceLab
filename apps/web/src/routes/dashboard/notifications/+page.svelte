<script lang="ts">
import { tick } from 'svelte';
import { resolve } from '$app/paths';
import { markRepositoryNotificationRead, type RepositoryNotification, readRepositoryNotifications } from '$lib/api/repository-watch';
import WorkIcon from '$lib/dashboard/WorkIcon.svelte';

const summaries: Record<RepositoryNotification['kind'], string> = {
  issue_opened: 'opened an issue',
  issue_commented: 'commented on an issue',
  pull_request_opened: 'opened a pull request',
  pull_request_merged: 'merged a pull request',
  pull_request_commented: 'commented on a pull request',
  pull_request_reviewed: 'reviewed a pull request',
};

let rows = $state<RepositoryNotification[]>([]);
let next = $state<number | null>(null);
let loading = $state(true);
let error = $state('');
let markError = $state('');
let active = $state<string | null>(null);
let list = $state<HTMLUListElement>();
let refreshButton = $state<HTMLButtonElement>();
let controller: AbortController | undefined;
let readsDuringRefresh: Set<string> | undefined;
const date = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' });

$effect(() => {
  const current = new AbortController();
  controller = current;
  void load(0, current.signal);
  return () => current.abort();
});

function refresh(): void {
  if (!loading && controller) void load(0, controller.signal);
}

function loadOlder(button: HTMLButtonElement): void {
  if (!loading && next !== null && controller) void load(next, controller.signal, button);
}

async function load(offset: number, signal: AbortSignal, from?: HTMLButtonElement): Promise<void> {
  loading = true;
  error = '';
  if (offset === 0) {
    markError = '';
    readsDuringRefresh = new Set();
  }
  try {
    const result = await readRepositoryNotifications(offset, signal);
    if (signal.aborted) return;
    const firstOlder = rows.length;
    // A refresh can return an older snapshot than a concurrent successful
    // Mark read. Reconcile only those IDs still present in this response.
    rows = offset === 0 ? result.items.map((row) =>
      readsDuringRefresh?.has(row.id) ? { ...row, read: true } : row,
    ) : [
      ...rows, ...result.items.filter((item) => !rows.some((row) => row.id === item.id)),
    ];
    if (from) {
      // Let the appended rows render while the original button still exists.
      // Never move focus if the reader has already left the button.
      await tick();
      if (signal.aborted) return;
      if (document.activeElement === from) {
        const link = list?.children.item(firstOlder)?.querySelector('a');
        if (link) link.focus();
        else if (result.next_offset === null) {
          const fallback = list?.lastElementChild?.querySelector('a') ?? refreshButton;
          fallback?.focus({ preventScroll: true });
        }
      }
    }
    next = result.next_offset;
  } catch {
    if (!signal.aborted) error = 'Unable to load notifications.';
  } finally {
    readsDuringRefresh = undefined;
    if (!signal.aborted) loading = false;
  }
}

async function mark(item: RepositoryNotification, button: HTMLButtonElement): Promise<void> {
  if (active) return;
  active = item.id;
  markError = '';
  try {
    await markRepositoryNotificationRead(item);
    readsDuringRefresh?.add(item.id);
    // The successful update replaces the button with a label. Keep keyboard
    // users on this notification without taking focus back if they moved on.
    if (document.activeElement === button) {
      button.closest('li')?.querySelector('a')?.focus({ preventScroll: true });
    }
    rows = rows.map((row) => row.id === item.id ? { ...row, read: true } : row);
  } catch {
    markError = 'Could not mark this notification as read. Try refreshing the inbox.';
  } finally {
    active = null;
  }
}
</script>

<svelte:head><title>Notifications · SourceLab</title></svelte:head>

<header>
  <div>
    <h1>Notifications</h1>
    <p>New activity from repositories you watch, filtered by your <a href={`${resolve('/@me/preferences')}#notification-preferences`}>notification preferences</a>.</p>
  </div>
  <button type="button" bind:this={refreshButton} onclick={refresh} aria-disabled={loading || undefined}>Refresh</button>
</header>

{#if markError}<p class="status" role="status">{markError}</p>{/if}

{#if rows.length > 0}
  <ul bind:this={list}>
    {#each rows as row (row.id)}
      <li class:unread={!row.read}>
        <WorkIcon kind={row.kind} />
        <div>
          <a href={row.href}>{row.title}</a>
          <p>{row.actor || 'A contributor'} {summaries[row.kind]} in {row.repository}</p>
          <time datetime={row.occurred_at}>{date.format(new Date(row.occurred_at))}</time>
        </div>
        {#if !row.read}
          <button type="button" aria-disabled={active !== null || undefined} onclick={(event) => mark(row, event.currentTarget)} aria-label={`Mark “${row.title}” as read`}>Mark read</button>
        {:else}
          <span class="read-label">Read</span>
        {/if}
      </li>
    {/each}
  </ul>
{/if}
{#if next !== null}
  <button type="button" onclick={(event) => loadOlder(event.currentTarget)} aria-disabled={loading || undefined}>Load older notifications</button>
{/if}
{#if loading}
  <p class="status" role="status">Loading notifications…</p>
{:else if error}
  <p class="status" role="status">{error}</p>
{:else if rows.length === 0}
  <p class="status" role="status">No matching notifications. Follow a repository with Watch or change which activity you want to see.</p>
{/if}

<style>
  header { display: flex; align-items: start; justify-content: space-between; flex-wrap: wrap; gap: var(--space-3); margin-block: var(--space-4); }
  h1 { margin: 0 0 var(--space-1); font: 700 var(--type-title) var(--font-ui); }
  p, time, .read-label { margin: 0; color: var(--color-ink-2); font: var(--type-meta) var(--font-ui); overflow-wrap: anywhere; }
  time, .read-label { font: var(--type-caption) var(--font-ui); }
  .status { padding-block: var(--space-3); }
  ul { display: grid; gap: var(--space-1); padding: 0; margin: 0 0 var(--space-4); list-style: none; }
  li {
    display: grid; grid-template-columns: auto minmax(0, 1fr) auto; gap: var(--space-3); align-items: start; padding: var(--space-3);
    border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control);
  }
  .unread { background: var(--color-surface-selected); border-inline-start: 3px solid var(--color-signal-1); }
  li a { color: var(--color-ink-1); font: 650 var(--type-meta) var(--font-ui); overflow-wrap: anywhere; }
  button {
    min-height: 32px; padding: var(--space-1) var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control);
    color: var(--color-ink-1); background: var(--color-surface-2); font: 650 var(--type-caption) var(--font-ui); cursor: pointer;
  }
  button[aria-disabled='true'] { cursor: wait; opacity: .75; }
  button:hover:not([aria-disabled='true']) { color: var(--color-signal-1); }
  @media (max-width: 470px) {
    li { grid-template-columns: auto minmax(0, 1fr); gap: var(--space-2); }
    li button, .read-label { grid-column: 2; justify-self: start; }
  }
</style>
