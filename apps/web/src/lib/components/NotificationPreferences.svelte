<script lang="ts">
  import { resolve } from '$app/paths';
  import {
    readNotificationPreferences, saveNotificationPreference, type NotificationCategory,
    type NotificationPreferences,
  } from '$lib/api/notification-preferences';

  const heading = $props.id();
  const categories = [
    { key: 'issues', title: 'Issues', detail: 'New issues and comments on issues.' },
    { key: 'pull_requests', title: 'Pull requests', detail: 'New pull requests, merges and conversation comments.' },
    { key: 'reviews', title: 'Reviews', detail: 'Submitted pull request reviews.' },
  ] as const;
  let enabled = $state<NotificationPreferences>();
  let saving = $state<Partial<Record<NotificationCategory, boolean>>>({});
  let errors = $state<Partial<Record<NotificationCategory, string>>>({});
  let failure = $state(false);
  let reload = $state(0);
  let saved = $state('');

  $effect(() => {
    void reload;
    const controller = new AbortController();
    failure = false;
    void readNotificationPreferences(controller.signal).then((settings) => {
      if (!controller.signal.aborted) enabled = settings;
    }).catch(() => {
      if (!controller.signal.aborted) failure = true;
    });
    return () => controller.abort();
  });

  async function save(category: NotificationCategory, title: string, value: boolean) {
    if (!enabled || saving[category]) return;
    const previous = enabled[category];
    saving[category] = true;
    errors[category] = '';
    saved = '';
    enabled[category] = value;
    try {
      enabled[category] = await saveNotificationPreference(category, value);
      saved = `${title} preference saved.`;
    } catch {
      enabled[category] = previous;
      errors[category] = `Could not save the ${title.toLowerCase()} preference. Try again.`;
    } finally {
      saving[category] = false;
    }
  }
</script>

<section id="notification-preferences" class="notifications-panel" aria-labelledby={heading}>
  <header>
    <h2 id={heading}>Notifications</h2>
    <p>Choose what appears in your <a href={resolve('/dashboard/notifications')}>in-app inbox</a> from repositories you watch.</p>
  </header>
  {#if enabled}
    <div class="options">
      {#each categories as category (category.key)}
        {@const description = `${heading}-${category.key}`}
        <div class="option">
          <label>
            <input type="checkbox" checked={enabled[category.key]} aria-describedby={description}
              disabled={saving[category.key]} onchange={(event) => { void save(category.key, category.title, event.currentTarget.checked); }} />
            <span class="label">{category.title}</span>
          </label>
          <p id={description}>{category.detail}</p>
          {#if errors[category.key]}<p role="alert">{errors[category.key]}</p>{/if}
        </div>
      {/each}
    </div>
    {#if saved}<p role="status">{saved}</p>{/if}
    <p>Turning a type off hides it without changing which repositories you watch. Turning it back on restores matching notifications with their previous read status.</p>
    <p>To stop all notifications from one repository, use its existing <strong>Watch</strong> control.</p>
  {:else if failure}
    <p role="alert">Could not load notification preferences.</p>
    <button type="button" onclick={() => { reload++; }}>Try again</button>
  {:else}
    <p role="status">Loading notification preferences…</p>
  {/if}
</section>

<style>
  .notifications-panel { display: grid; min-width: 0; gap: var(--space-3); margin-block-start: var(--space-8); padding: var(--space-5); border: 1px solid var(--color-line-2); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  h2, p { margin: 0; overflow-wrap: anywhere; }
  h2 { color: var(--color-ink-1); font: 650 var(--type-subheading) var(--font-ui); }
  p { color: var(--color-ink-2); font: var(--type-meta) var(--font-ui); }
  header, .options { display: grid; gap: var(--space-2); }
  .option { display: grid; gap: var(--space-1); padding-block: var(--space-2); border-block-start: 1px solid var(--color-line-1); }
  label { display: flex; align-items: center; gap: var(--space-2); min-width: 0; width: fit-content; min-height: 32px; color: var(--color-ink-1); font: 650 var(--type-body) var(--font-ui); }
  label input { flex: none; width: 1.15rem; height: 1.15rem; margin: 0; accent-color: var(--color-signal-1); }
  a { color: var(--color-signal-1); }
  button { justify-self: start; min-height: 36px; padding: var(--space-1) var(--space-3); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); color: var(--color-ink-1); background: var(--color-surface-2); font: inherit; }
</style>
