<script lang="ts">
  import { resolve } from '$app/paths';
  import SettingsPanel from '$lib/components/SettingsPanel.svelte';
  import { authState } from '$lib/auth.svelte';
  import {
    type IssueEmailPreference, readIssueEmailPreference, saveIssueEmailPreference,
  } from '$lib/api/notification-preferences';

  const heading = $props.id();
  let { refresh }: { refresh: number } = $props();
  let view = $state<IssueEmailPreference>();
  let error = $state('');
  let notice = $state('');
  let saving = $state(false);
  let reload = $state(0);
  let controller: AbortController | undefined;

  $effect(() => {
    const account = authState.user;
    void account?.id;
    void account?.email;
    void reload;
    void refresh;
    view = undefined;
    error = '';
    notice = '';
    saving = false;
    const current = new AbortController();
    controller = current;
    void readIssueEmailPreference(current.signal).then((settings) => {
      if (!current.signal.aborted) view = settings;
    }).catch(() => {
      if (!current.signal.aborted) error = 'Could not load email notification preferences.';
    });
    return () => current.abort();
  });

  async function save(input: HTMLInputElement) {
    if (!view || !controller || saving) return;
    const { signal } = controller;
    const previous = view;
    const enabled = input.checked;
    saving = true;
    error = '';
    notice = '';
    try {
      const next = await saveIssueEmailPreference(enabled, signal);
      if (signal.aborted) return;
      view = next;
      notice = next.issue_opened ? 'New issue emails are on.' : 'New issue emails are off.';
    } catch (cause) {
      if (!signal.aborted) {
        input.checked = previous.issue_opened;
        error = cause instanceof Error ? cause.message : 'Could not save the email preference. Try again.';
      }
    } finally {
      if (!signal.aborted) saving = false;
    }
  }
</script>

<SettingsPanel {heading} title="Email notifications"
  description="Email is separate from your in-app inbox. Nothing is enabled by default.">
  {#if view}
    <label class="preference">
      <input type="checkbox" checked={view.issue_opened}
        aria-describedby={`${heading}-details`}
        aria-disabled={saving || undefined}
        disabled={view.issue_opened ? !view.can_disable : !view.can_enable}
        onclick={(event) => { if (saving) event.preventDefault(); }}
        onchange={(event) => { void save(event.currentTarget); }} />
      <span>New issues on watched repositories</span>
    </label>
    <p id={`${heading}-details`}>Only issues opened by other people after you opt in. Email does not include the issue or repository name.</p>
    {#if view.reason}
      <p>{view.reason}</p>
      {#if !view.verified}
        <a href={resolve('/@me/preferences') + '#email-verification'}>Verify your email</a>
      {/if}
    {/if}
    {#if notice}<p role="status">{notice}</p>{/if}
    {#if error}<p role="alert">{error}</p>{/if}
  {:else if error}
    <p role="alert">{error}</p>
    <button type="button" onclick={() => reload++}>Try again</button>
  {:else}
    <p role="status">Loading email notification preferences…</p>
  {/if}
</SettingsPanel>

<style>
  .preference { display: flex; align-items: center; gap: var(--space-2); min-height: 32px; width: fit-content; color: var(--color-ink-1); font: 650 var(--type-body) var(--font-ui); }
  .preference input { flex: none; width: 1.15rem; height: 1.15rem; margin: 0; accent-color: var(--color-signal-1); }
  input[aria-disabled='true'] { cursor: wait; opacity: .75; }
  a { color: var(--color-signal-1); }
</style>
