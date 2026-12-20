<script lang="ts">
  import { goto } from '$app/navigation';
  import { onDestroy, tick } from 'svelte';
  import { deleteWorkPull } from '$lib/api/work';
  import { dismissOnBackdrop } from '$lib/components/dismiss-on-backdrop';

  let { pullId, returnHref, disabled, busyChanged }: {
    pullId: string;
    returnHref: string;
    disabled: boolean;
    busyChanged: (busy: boolean) => void;
  } = $props();

  const id = $props.id();
  let trigger = $state<HTMLButtonElement>();
  let dialog: HTMLDialogElement;
  let cancel: HTMLButtonElement;
  let busy = $state(false);
  let deleted = $state(false);
  let error = $state('');
  let active = true;

  onDestroy(() => {
    active = false;
    if (busy) busyChanged(false);
  });

  function open() {
    if (disabled || busy || deleted) return;
    error = '';
    dialog.showModal();
    cancel.focus();
  }

  function finish() {
    if (!deleted) trigger?.focus();
  }

  async function remove(event: SubmitEvent) {
    event.preventDefault();
    if (busy || disabled || deleted) return;
    busy = true;
    busyChanged(true);
    error = '';
    try {
      await deleteWorkPull(pullId);
      if (!active) return;
      deleted = true;
      dialog.close();
      await goto(returnHref, { replaceState: true });
    } catch (cause) {
      if (active && !deleted) error = cause instanceof Error ? cause.message : 'Unable to delete the pull request.';
    } finally {
      if (active) {
        busy = false;
        busyChanged(false);
        if (error) {
          await tick();
          if (dialog.open && (document.activeElement === dialog || !dialog.contains(document.activeElement))) cancel.focus();
        }
      }
    }
  }
</script>

{#if deleted}
  <a href={returnHref}>Return to pull requests</a>
{:else}
  <button type="button" class="pull-delete-trigger" bind:this={trigger} disabled={disabled || busy} onclick={open}>Delete pull request</button>
{/if}
<dialog class="settings-dialog settings-controls overlay-glass" use:dismissOnBackdrop bind:this={dialog}
  aria-labelledby={id + '-title'} aria-describedby={id + '-description'} closedby={busy ? 'none' : 'closerequest'}
  oncancel={(event) => { if (busy) event.preventDefault(); }} onclose={finish}>
  <form onsubmit={remove}>
    <h2 id={id + '-title'}>Delete pull request?</h2>
    <p id={id + '-description'}>This removes the request and its discussion from view. It won't change branches or undo a merge.</p>
    {#if error}<p role="alert">{error}</p>{/if}
    <div class="settings-actions">
      <button type="button" bind:this={cancel} disabled={busy} onclick={() => dialog.close()}>Cancel</button>
      <button type="submit" class="settings-danger" disabled={busy}>{busy ? 'Deleting…' : 'Confirm deletion'}</button>
    </div>
  </form>
</dialog>
