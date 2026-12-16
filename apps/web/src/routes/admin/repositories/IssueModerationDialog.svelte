<script lang="ts">
  import { onDestroy, tick } from 'svelte';
  import { moderateInventoryIssue, type AdminRepository } from '$lib/api/admin-repositories';
  import { dismissOnBackdrop } from '$lib/components/dismiss-on-backdrop';

  type Action = 'close' | 'delete';
  let { onComplete }: { onComplete: (message: string) => void } = $props();
  const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
  let dialog = $state<HTMLDialogElement>();
  let input = $state<HTMLInputElement>();
  let cancel = $state<HTMLButtonElement>();
  let repo = $state<Pick<AdminRepository, 'id' | 'slug'>>();
  let issue = $state('');
  let step = $state<Action>();
  let error = $state('');
  let pending = $state(false);
  let active = true;
  onDestroy(() => { active = false; });

  export async function open(repository: AdminRepository) {
    if (!dialog || dialog.open || !active) return;
    repo = { id: repository.id, slug: repository.slug };
    issue = '';
    step = undefined;
    error = '';
    await tick();
    if (active && !dialog.open) {
      dialog.showModal();
      input?.focus();
    }
  }

  async function prepare(action: Action) {
    if (!repo || pending) return;
    const exact = issue.trim().toLowerCase();
    if (!uuid.test(exact)) {
      error = 'Enter the issue UUID from the end of its URL.';
      input?.focus();
      return;
    }
    issue = exact;
    error = '';
    step = action;
    await tick();
    cancel?.focus();
  }

  async function submit() {
    if (!repo || !step || pending || !uuid.test(issue)) return;
    const { id, slug } = repo;
    const action = step;
    pending = true;
    error = '';
    try {
      await moderateInventoryIssue(id, issue, action);
      if (!active) return;
      dialog?.close();
      onComplete(`Issue ${action === 'close' ? 'closed' : 'deleted'} in ${slug}.`);
    } catch (cause) {
      if (active) error = cause instanceof Error ? cause.message : 'Could not change this issue.';
    } finally {
      if (active) pending = false;
    }
  }
</script>

<dialog use:dismissOnBackdrop class="settings-dialog settings-controls overlay-glass" bind:this={dialog}
  aria-labelledby="issue-moderation-title" aria-describedby="issue-moderation-description"
  oncancel={(event) => { if (pending) event.preventDefault(); }}>
  {#if repo}
    <h2 id="issue-moderation-title">{step === 'delete' ? 'Delete issue?' : step === 'close' ? 'Close issue?' : 'Manage issue'}</h2>
    <p id="issue-moderation-description">
      {#if step === 'delete'}
        This permanently deletes the issue in <strong>{repo.slug}</strong>, including its discussion. This cannot be undone.
      {:else if step === 'close'}
        This closes the issue in <strong>{repo.slug}</strong> without deleting its discussion.
      {:else}
        Enter the issue UUID from a link shared by someone with access to <strong>{repo.slug}</strong>. This action doesn’t give you access to the issue’s contents.
      {/if}
    </p>
    {#if step}
      <p class="issue-id">Issue <code>{issue}</code></p>
    {:else}
      <label for="issue-moderation-id">Issue UUID</label>
      <input id="issue-moderation-id" bind:this={input} bind:value={issue} maxlength="36" spellcheck="false"
        autocomplete="off" aria-invalid={error ? 'true' : undefined} oninput={() => { error = ''; }} />
    {/if}
    {#if error}<p role="alert">{error}</p>{/if}
    <div class="settings-actions">
      <button type="button" bind:this={cancel} aria-disabled={pending} onclick={() => { if (!pending) dialog?.close(); }}>Cancel</button>
      {#if step}
        <button type="button" class:danger={step === 'delete'} aria-disabled={pending} onclick={() => void submit()}>
          {pending ? 'Saving…' : step === 'close' ? 'Confirm close' : 'Confirm deletion'}
        </button>
      {:else}
        <button type="button" onclick={() => void prepare('close')}>Close issue</button>
        <button type="button" class="danger" onclick={() => void prepare('delete')}>Delete issue</button>
      {/if}
    </div>
  {/if}
</dialog>

<style>
  p, .issue-id { overflow-wrap: anywhere; }
  p[role='alert'], .danger { color: var(--color-status-error); }
  button[aria-disabled='true'] { cursor: wait; opacity: .65; }
</style>
