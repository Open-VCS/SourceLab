<script lang="ts">
  import { type Announcement, announcementsChanged, fetchActiveAnnouncements } from '$lib/api/announcements';
  import { authState } from '$lib/auth.svelte';
  import AnnouncementBanner from './AnnouncementBanner.svelte';

  const storageKey = 'versionlab.instance-announcements.dismissed';
  const refreshInterval = 60_000;
  let active = $state<Announcement[]>([]);
  let dismissed = $state<string[]>([]);
  let now = $state(0);
  const visible = $derived(active.filter(({ revision, dismissible, ends_at }) =>
    (!ends_at || Date.parse(ends_at) > now) && (!dismissible || !dismissed.includes(revision)),
  ));

  function readDismissal(): string[] {
    try {
      const stored: unknown = JSON.parse(localStorage.getItem(storageKey) ?? '[]');
      return Array.isArray(stored) ? stored.slice(0, 64).filter((value): value is string => typeof value === 'string' && value.length === 36) : [];
    } catch { return []; }
  }

  function dismiss(item: Announcement): void {
    dismissed = [...new Set([item.revision, ...dismissed, ...readDismissal()])].slice(0, 64);
    try { localStorage.setItem(storageKey, JSON.stringify(dismissed)); } catch { /* Keep dismissal for this page. */ }
  }

  $effect(() => {
    dismissed = readDismissal();
  });

  $effect(() => {
    const status = authState.status;
    // Track account changes even if both states are authenticated.
    const actor = authState.user?.id;
    active = [];
    if (status === 'loading') return;
    const abort = new AbortController();
    let pending = false;
    let refreshQueued = false;
    async function refresh() {
      now = Date.now();
      if (document.hidden || abort.signal.aborted) return;
      if (pending) {
        refreshQueued = true;
        return;
      }
      pending = true;
      try {
        const items = await fetchActiveAnnouncements(abort.signal);
        if (!abort.signal.aborted && status === authState.status && actor === authState.user?.id) active = items;
      } catch {
        if (!abort.signal.aborted) active = [];
      } finally {
        pending = false;
        if (refreshQueued) {
          refreshQueued = false;
          void refresh();
        }
      }
    }
    const storage = (event: StorageEvent) => {
      if (event.key === storageKey || event.key === null) dismissed = readDismissal();
    };
    const timer = window.setInterval(() => { void refresh(); }, refreshInterval);
    const wake = () => { void refresh(); };
    document.addEventListener('visibilitychange', wake);
    window.addEventListener(announcementsChanged, wake);
    window.addEventListener('storage', storage);
    void refresh();
    return () => {
      abort.abort();
      window.clearInterval(timer);
      document.removeEventListener('visibilitychange', wake);
      window.removeEventListener(announcementsChanged, wake);
      window.removeEventListener('storage', storage);
    };
  });

  $effect(() => {
    const next = active.reduce((earliest, item) => {
      const end = item.ends_at ? Date.parse(item.ends_at) : Infinity;
      return end > now ? Math.min(earliest, end) : earliest;
    }, Infinity);
    if (next === Infinity) return;
    const timer = window.setTimeout(() => { now = Date.now(); }, Math.max(0, Math.min(2_147_483_647, next - Date.now())));
    return () => window.clearTimeout(timer);
  });
</script>

{#if visible.length}
  <div class="notices" aria-live="polite">
    {#each visible as item (item.revision)}
      <AnnouncementBanner {item} ondismiss={() => dismiss(item)} />
    {/each}
  </div>
{/if}

<style>
  .notices { display: grid; gap: var(--space-2); min-width: 0; padding: var(--space-2) var(--space-4); }
</style>
