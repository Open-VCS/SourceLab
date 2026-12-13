<script lang="ts">
  import { feedback } from '$lib/feedback';
import { page } from '$app/state';
import { readRepositoryWatch, setRepositoryWatch, type WatchStatus } from '$lib/api/repository-watch';
import { authState } from '$lib/auth.svelte';
import WorkIcon from '$lib/dashboard/WorkIcon.svelte';

let { repoId }: { readonly repoId: string } = $props();
let status = $state<WatchStatus | null>(null);
let busy = $state(false);
let error = $state('');
let retry = $state(0);
let generation = 0;

$effect(() => {
  if (authState.status === 'loading') return;
  const controller = new AbortController();
  const id = repoId;
  void retry;
  status = null;
  error = '';
  busy = false;
  void readRepositoryWatch(id, controller.signal).then((data) => {
    if (!controller.signal.aborted) status = data;
  }).catch(() => {
    if (!controller.signal.aborted) error = 'Watch status is unavailable.';
  });
  return () => {
    generation++;
    controller.abort();
  };
});

async function toggle(): Promise<void> {
  if (!status || busy) return;
  const request = generation;
  const watch = !status.watching;
  busy = true;
  error = '';
  try {
    const result = await setRepositoryWatch(repoId, watch);
    if (request === generation) status = result;
  } catch {
    if (request === generation) error = 'Could not update your watch. Try again.';
  } finally {
    if (request === generation) busy = false;
  }
}

const formatCount = new Intl.NumberFormat();
const signIn = $derived(`/sign-in?${new URLSearchParams({ return_to: `${page.url.pathname}${page.url.search}` })}`);
</script>

<div class="watch">
  {#if status}
    <div class="watch-action">
      {#if authState.isAuthenticated}
        <button type="button" disabled={busy} use:feedback={status.watching} aria-pressed={status.watching} onclick={toggle}>
          <WorkIcon kind="notifications" />
          {status.watching ? 'Unwatch' : 'Watch'}
        </button>
      {:else}
        <a href={signIn}><WorkIcon kind="notifications" /> Sign in to watch</a>
      {/if}
      <span class="watch-count" use:feedback={status.count} aria-live="polite">{formatCount.format(status.count)} {status.count === 1 ? 'watcher' : 'watchers'}</span>
    </div>
    {#if status.watching}
      <a class="inbox" href="/dashboard/notifications">View notifications</a>
    {/if}
  {:else if !error}
    <span class="watch-count" role="status">Loading watch status…</span>
  {/if}

  {#if error}
    <p role="status">{error}</p>
    {#if !status}<button type="button" onclick={() => retry += 1}>Try again</button>{/if}
  {/if}
</div>

<style>
  .watch { display: grid; gap: var(--space-2); min-width: 0; }
  .watch-action { display: flex; align-items: center; flex-wrap: wrap; gap: var(--space-2); }
  .watch-count { color: var(--color-ink-2); font: 500 var(--type-caption) var(--font-ui); font-variant-numeric: tabular-nums; }
  button, .watch-action a {
    display: inline-flex; align-items: center; gap: var(--space-2); padding: var(--space-1) var(--space-2); min-height: 32px;
    border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1);
    background: var(--color-surface-2); font: 600 var(--type-meta) var(--font-ui);
    text-decoration: none; cursor: pointer;
  }
  button:disabled { cursor: wait; opacity: .75; }
  button[aria-pressed='true'] { background: var(--color-surface-selected); }
  button:hover:not(:disabled), a:hover { color: var(--color-signal-1); }
  .inbox, p { margin: 0; font: var(--type-caption) var(--font-ui); }
</style>
