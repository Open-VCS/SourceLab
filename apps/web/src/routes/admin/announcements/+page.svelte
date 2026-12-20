<script lang="ts">
  import { resolve } from '$app/paths';
  import { onMount } from 'svelte';
  import {
    type Announcement, type AnnouncementDraft, announcementsChanged, announcementSeverities,
    fetchAdminAnnouncements, removeAnnouncement, saveAnnouncement,
  } from '$lib/api/announcements';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import AnnouncementBanner from '$lib/components/AnnouncementBanner.svelte';

  initialiseAuth();
  const blank = (): AnnouncementDraft => ({
    title: '', message: '', audience: 'signed_in', severity: 'info',
    dismissible: true, starts_at: null, ends_at: null,
  });
  const format = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' });
  let items = $state<Announcement[]>([]);
  let edit = $state<Announcement>();
  let confirming = $state<Announcement>();
  let draft = $state(blank());
  let begins = $state('');
  let ends = $state('');
  let next = $state<number | null>(null);
  let offset = $state(0);
  let generation = $state(0);
  let now = $state(0);
  let loading = $state(false);
  let saving = $state(false);
  let readError = $state('');
  let actionError = $state('');
  let notice = $state('');
  let titleInput = $state<HTMLInputElement>();

  onMount(() => {
    const tick = () => { now = Date.now(); };
    tick();
    const timer = window.setInterval(tick, 15_000);
    return () => window.clearInterval(timer);
  });

  $effect(() => {
    const query = { offset, generation };
    if (!authState.isAdmin) return;
    const abort = new AbortController();
    loading = true;
    readError = '';
    items = [];
    next = null;
    void fetchAdminAnnouncements(query.offset, abort.signal).then((response) => {
      if (abort.signal.aborted) return;
      now = Date.now();
      items = response.items;
      next = response.next_offset;
    }).catch((cause: unknown) => {
      if (!abort.signal.aborted) readError = messageFor(cause, 'Unable to read announcements.');
    }).finally(() => {
      if (!abort.signal.aborted) loading = false;
    });
    return () => abort.abort();
  });

  function localDate(value: string | null): string {
    if (!value) return '';
    const original = new Date(value);
    const adjusted = new Date(original.getTime() - original.getTimezoneOffset() * 60_000);
    return adjusted.toISOString().slice(0, 19);
  }

  function dateValue(value: string): string | null {
    if (!value) return null;
    const time = new Date(value);
    if (!Number.isFinite(time.getTime())) throw new Error('Enter a valid time in your local timezone.');
    return time.toISOString();
  }

  function messageFor(cause: unknown, fallback: string): string {
    return cause instanceof Error ? cause.message : fallback;
  }

  function clear() {
    edit = undefined;
    confirming = undefined;
    draft = blank();
    begins = '';
    ends = '';
    actionError = '';
  }

  function open(item: Announcement) {
    edit = item;
    confirming = undefined;
    draft = { ...item };
    begins = localDate(item.starts_at);
    ends = localDate(item.ends_at);
    actionError = '';
    notice = '';
    titleInput?.focus();
  }

  function refresh() {
    offset = 0;
    generation += 1;
    window.dispatchEvent(new Event(announcementsChanged));
  }

  async function submit(event: SubmitEvent) {
    event.preventDefault();
    if (saving) return;
    saving = true;
    actionError = '';
    notice = '';
    try {
      await saveAnnouncement({
        title: draft.title, message: draft.message, audience: draft.audience,
        severity: draft.severity, dismissible: draft.dismissible,
        starts_at: dateValue(begins), ends_at: dateValue(ends),
      }, edit);
      notice = edit ? 'Announcement updated.' : 'Announcement published.';
      clear();
      refresh();
    } catch (cause: unknown) {
      actionError = messageFor(cause, 'Unable to save the announcement.');
    } finally {
      saving = false;
    }
  }

  async function remove(item: Announcement) {
    if (saving) return;
    saving = true;
    actionError = '';
    notice = '';
    try {
      await removeAnnouncement(item);
      if (edit?.id === item.id) clear();
      confirming = undefined;
      notice = 'Announcement removed.';
      refresh();
    } catch (cause: unknown) {
      actionError = messageFor(cause, 'Unable to remove the announcement.');
    } finally {
      saving = false;
    }
  }

  function publicationStatus(item: Announcement): string {
    if (item.ends_at && Date.parse(item.ends_at) <= now) return 'Expired';
    return Date.parse(item.starts_at) > now ? 'Scheduled' : 'Active';
  }
</script>

<svelte:head><title>Announcements · SourceLab</title></svelte:head>

<section class="admin-announcements" aria-labelledby="announcements-title">
  <header>
    {#if authState.isAdmin}<a href={resolve('/admin/settings')}>Server settings</a>{/if}
    <h1 id="announcements-title">Announcements</h1>
    <p>Publish time-limited or ongoing messages at the top of SourceLab’s website. The five most recent active announcements that match a visitor’s audience are shown. No email or native Lore notifications are sent.</p>
  </header>

  {#if authState.isLoading}
    <p role="status">Checking your session…</p>
  {:else if !authState.isAdmin}
    <p role="alert">Only an instance administrator can manage announcements.</p>
  {:else}
    {#if notice}<p role="status">{notice}</p>{/if}
    {#if actionError}<p role="alert">{actionError}</p>{/if}
    <div class="workspace">
      <form onsubmit={submit} class="panel">
        <h2>{edit ? 'Edit announcement' : 'New announcement'}</h2>
        <fieldset disabled={saving}>
          <label for="announcement-title">Title</label>
          <input id="announcement-title" bind:this={titleInput} bind:value={draft.title} required maxlength="120" />
          <label for="announcement-message">Message</label>
          <textarea id="announcement-message" rows="5" bind:value={draft.message} required maxlength="1200" aria-describedby="announcement-format"></textarea>
          <small id="announcement-format">Plain text only. Line breaks are kept.</small>
          <div class="fields">
            <div>
              <label for="announcement-audience">Audience</label>
              <select id="announcement-audience" bind:value={draft.audience}>
                <option value="signed_in">Signed-in users</option>
                <option value="public">Everyone, including visitors</option>
              </select>
            </div>
            <div>
              <label for="announcement-severity">Appearance</label>
              <select id="announcement-severity" bind:value={draft.severity}>
                {#each Object.entries(announcementSeverities) as [value, label] (value)}
                  <option {value}>{label}</option>
                {/each}
              </select>
            </div>
            <div>
              <label for="announcement-begins">Start (optional)</label>
              <input id="announcement-begins" type="datetime-local" step="1" bind:value={begins} aria-describedby="announcement-schedule" />
            </div>
            <div>
              <label for="announcement-ends">End (optional)</label>
              <input id="announcement-ends" type="datetime-local" step="1" bind:value={ends} aria-describedby="announcement-schedule" />
            </div>
          </div>
          <small id="announcement-schedule">Times are local to your browser. Leave Start blank to publish immediately, or End blank to keep it visible until removed.</small>
          <label class="toggle"><input type="checkbox" bind:checked={draft.dismissible} /> Let people dismiss it in their browser</label>
          <div class="buttons">
            <button class="primary" type="submit">{edit ? 'Save changes' : 'Publish announcement'}</button>
            {#if edit}<button type="button" onclick={clear}>Cancel edit</button>{/if}
          </div>
        </fieldset>
        {#if draft.title.trim() || draft.message.trim()}
          <div class="preview">
            <h3>Banner preview</h3>
            <AnnouncementBanner item={draft} />
          </div>
        {/if}
      </form>
      <section class="panel listings" aria-labelledby="announcement-list-heading">
        <h2 id="announcement-list-heading">Published announcements</h2>
        {#if readError}
          <p role="alert">{readError}</p>
          <button type="button" onclick={() => { generation += 1; }}>Retry</button>
        {:else if loading}
          <p role="status">Loading announcements…</p>
        {:else if items.length === 0}
          <p>No announcements on this page.</p>
        {:else}
          <ul>
            {#each items as item (item.id)}
              <li>
                <p class="item-title"><strong>{item.title}</strong> <span>{publicationStatus(item)}</span></p>
                <p class="muted">{announcementSeverities[item.severity]} · {item.audience === 'public' ? 'Everyone' : 'Signed-in users'}</p>
                <p class="muted">
                  <time datetime={item.starts_at}>{format.format(new Date(item.starts_at))}</time>
                  {#if item.ends_at} to <time datetime={item.ends_at}>{format.format(new Date(item.ends_at))}</time>{:else} · No end time{/if}
                </p>
                <div class="buttons">
                  <button type="button" aria-label={`Edit ${item.title}`} onclick={() => open(item)} disabled={saving}>Edit</button>
                  {#if confirming?.id === item.id}
                    <button type="button" aria-label={`Confirm removal of ${item.title}`} onclick={() => void remove(item)} disabled={saving}>Confirm removal</button>
                    <button type="button" onclick={() => { confirming = undefined; }} disabled={saving}>Cancel</button>
                  {:else}
                    <button type="button" aria-label={`Remove ${item.title}`} onclick={() => { confirming = item; }} disabled={saving}>Remove</button>
                  {/if}
                </div>
              </li>
            {/each}
          </ul>
        {/if}
        {#if offset !== 0 || next !== null}
          <div class="buttons">
            {#if offset !== 0}<button type="button" onclick={() => { offset = 0; }}>First page</button>{/if}
            {#if next !== null}<button type="button" onclick={() => { if (next !== null) offset = next; }}>Next page</button>{/if}
          </div>
        {/if}
      </section>
    </div>
  {/if}
</section>

<style>
  .admin-announcements { display: grid; gap: var(--space-5); padding: var(--space-6); min-width: 0; max-width: 90rem; margin: 0 auto; }
  .workspace { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: var(--space-4); }
  .panel { display: grid; align-content: start; gap: var(--space-4); min-width: 0; padding: var(--space-4); background: var(--color-surface-1); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); }
  header { display: grid; gap: var(--space-2); }
  h1, h2, h3, p { margin: 0; }
  header p, .muted, small { color: var(--color-ink-2); }
  a { color: var(--color-signal-1); justify-self: start; }
  fieldset { display: grid; gap: var(--space-2); border: 0; padding: 0; margin: 0; min-width: 0; }
  .fields { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--space-3); }
  .fields > div, .preview { display: grid; min-width: 0; gap: var(--space-2); }
  input, textarea, select, button { font: inherit; color: var(--color-ink-1); background: var(--color-surface-2); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); padding: var(--space-2); min-height: 44px; min-width: 0; max-width: 100%; }
  .toggle { display: flex; align-items: center; gap: var(--space-2); }
  .toggle input { min-height: auto; }
  label, .primary { font-weight: 600; }
  .primary { border-color: var(--color-signal-1); color: var(--color-signal-1); }
  .buttons { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  ul { display: grid; list-style: none; margin: 0; padding: 0; }
  li { display: grid; gap: var(--space-2); padding-block: var(--space-3); border-block-start: var(--border-width) solid var(--color-line-1); overflow-wrap: anywhere; }
  .item-title { display: flex; justify-content: space-between; flex-wrap: wrap; gap: var(--space-2); }
  .item-title span { color: var(--color-ink-2); }
  @media (max-width: 1080px) { .workspace { grid-template-columns: minmax(0, 1fr); } }
  @media (max-width: 600px) { .admin-announcements { padding: var(--space-4); } .fields { grid-template-columns: minmax(0, 1fr); } }
</style>
