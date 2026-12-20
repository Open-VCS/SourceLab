<script lang="ts">
  import { type AnnouncementDraft, announcementSeverities } from '$lib/api/announcements';

  let { item, ondismiss }: { item: AnnouncementDraft; ondismiss?: () => void } = $props();
</script>

<section class="banner" data-severity={item.severity} aria-label={`${announcementSeverities[item.severity]} announcement`}>
  <div>
    <span class="severity">{announcementSeverities[item.severity]}</span>
    <p class="title">{item.title}</p>
    <p class="message">{item.message}</p>
  </div>
  {#if item.dismissible && ondismiss}
    <button type="button" aria-label={`Dismiss announcement: ${item.title}`} onclick={ondismiss}>×</button>
  {/if}
</section>

<style>
  .banner {
    --accent: var(--color-signal-1);
    display: flex; justify-content: space-between; align-items: flex-start; gap: var(--space-2);
    min-width: 0; padding: var(--space-3) var(--space-4);
    color: var(--color-ink-1); background: var(--color-surface-1);
    border: var(--border-width) solid var(--color-line-1); border-inline-start: 3px solid var(--accent);
    border-radius: var(--radius-control); overflow-wrap: anywhere;
  }
  [data-severity='warning'] { --accent: var(--color-warning, #b87917); }
  [data-severity='critical'] { --accent: var(--color-danger, #bd3b49); }
  p { margin: 0; }
  .severity { color: var(--color-ink-2); font-size: .8rem; }
  .title { font-weight: 700; }
  .message { white-space: pre-wrap; }
  button { color: inherit; font-size: 1.3rem; background: transparent; border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); min-width: 44px; min-height: 44px; }
  button:hover { background: var(--color-surface-2); }
</style>
