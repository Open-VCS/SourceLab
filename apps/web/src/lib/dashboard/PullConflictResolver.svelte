<script lang="ts">
  import { onDestroy, tick } from 'svelte';
  import {
    previewPullConflicts, savePullResolutions, type ConflictPreview, type PullConflictReport,
  } from '$lib/api/pull-conflicts';
  import { isRequestAccessDenied, RequestStatusError } from '$lib/api/request';
  import type { WorkPullDetail } from '$lib/api/work';
  import { dismissOnBackdrop } from '$lib/components/dismiss-on-backdrop';

  import ConflictFileEditor from './ConflictFileEditor.svelte';
  import { startDraft, assembled, type Draft } from './conflict-draft';

  let { pull, report, onSaved }: {
    pull: WorkPullDetail;
    report: PullConflictReport;
    onSaved: () => Promise<void>;
  } = $props();
  const uid = $props.id();
  let dialog: HTMLDialogElement;
  let preview = $state<ConflictPreview>();
  let drafts = $state<Draft[]>([]);
  let index = $state(0);
  let loading = $state(false);
  let saving = $state(false);
  let blocked = $state(false);
  let discarding = $state(false);
  let error = $state('');
  let request: AbortController | undefined;
  const file = $derived(preview?.files[index]);
  const draft = $derived(drafts[index]);
  const edited = $derived(drafts.filter((draft) => draft.reviewing).length);
  const ready = $derived(preview && edited === preview.files.length && !saving && !blocked);
  const staleMessage = 'The reviewed revisions have changed. Close this editor and refresh the pull request before resolving conflicts.';
  onDestroy(() => request?.abort());

  function clear() {
    request?.abort();
    preview = undefined;
    drafts = [];
    loading = saving = blocked = discarding = false;
    error = '';
    index = 0;
  }

  async function open() {
    clear();
    dialog.showModal();
    loading = true;
    request = new AbortController();
    const controller = request;
    try {
      const snapshot = await previewPullConflicts(pull.repository_id, pull.id,
        AbortSignal.any([controller.signal, AbortSignal.timeout(30_000)]));
      if (controller.signal.aborted) return;
      const paths = new Set(snapshot.files.map(({ path }) => path));
      if (snapshot.base_revision !== report.base_revision || snapshot.head_revision !== report.head_revision ||
        paths.size !== snapshot.files.length || paths.size !== report.count || report.paths.some((path) => !paths.has(path))) {
        throw new Error(staleMessage);
      }
      preview = snapshot;
      drafts = snapshot.files.map(startDraft);
    } catch (cause) {
      if (!controller.signal.aborted) error = cause instanceof Error ? cause.message : 'Could not load the conflicted files.';
    } finally {
      if (!controller.signal.aborted) loading = false;
    }
  }

  async function dismiss(event?: Event) {
    event?.preventDefault();
    if (saving) return;
    if (drafts.some(draft => draft.dirty)) {
      discarding = true;
      await tick();
      dialog.querySelector<HTMLButtonElement>('[data-keep]')?.focus();
    } else dialog.close();
  }

  async function save() {
    if (!ready || !preview) return;
    const contents = drafts.map(assembled);
    const controller = request;
    saving = true;
    error = '';
    try {
      await savePullResolutions(pull.repository_id, pull.id, preview, contents);
    } catch (cause) {
      if (controller?.signal.aborted) return;
      error = cause instanceof Error ? cause.message : 'Could not confirm the resolution.';
      if (isRequestAccessDenied(cause) || (cause instanceof RequestStatusError && cause.status === 404)) {
        preview = undefined;
        drafts = [];
        blocked = true;
      } else if (cause instanceof RequestStatusError && cause.status === 409) {
        error += ' Close this editor and refresh the pull request before trying again.';
        blocked = true;
      }
      saving = false;
      return;
    }
    if (controller?.signal.aborted) return;
    dialog.close();
    await onSaved();
  }
</script>

<div class="settings-controls opener">
  <button type="button" onclick={open}>Resolve conflicts</button>
</div>
<dialog bind:this={dialog} use:dismissOnBackdrop aria-labelledby="{uid}-title" class:workspace-open={Boolean(preview && !discarding)} class="settings-controls settings-dialog overlay-glass resolver"
  oncancel={dismiss} onclose={clear}>
  <h2 id="{uid}-title">Resolve conflicts</h2>
  {#if discarding}
    <p>Discard your unsaved resolutions?</p>
    <div class="settings-actions">
      <button type="button" data-keep onclick={() => discarding = false}>Keep editing</button>
      <button type="button" onclick={() => dialog.close()}>Discard edits</button>
    </div>
  {:else}
    <p>Saves to <code>{pull.source_branch}</code>. The pull request stays open; <code>{pull.target_branch}</code> is unchanged.</p>
    {#if error}<p role="alert">{error}</p>{/if}
    {#if loading}<p role="status">Loading conflicted files…</p>{/if}
    <form onsubmit={(event) => { event.preventDefault(); void save(); }}>
      {#if preview && file && draft}
        <label for="{uid}-file">Conflicted file</label>
        <select id="{uid}-file" bind:value={index} disabled={saving}>
          {#each preview.files as item, i (item.path)}<option value={i}>{item.path}</option>{/each}
        </select>
        {#key file.path}
          <ConflictFileEditor {file} {draft} source={pull.source_branch} target={pull.target_branch}
            locked={saving || blocked} update={(next) => drafts[index] = next} />
        {/key}

      {/if}
      <footer class="resolver-footer">
        {#if preview}<p role="status">{edited} / {preview.files.length} {preview.files.length === 1 ? 'file' : 'files'} resolved</p>{/if}
        <div class="settings-actions">
        <button type="button" disabled={saving} onclick={() => dismiss()}>Cancel</button>
        {#if preview}<button type="submit" disabled={!ready}>{saving ? 'Saving…' : 'Save resolutions'}</button>{/if}
        </div>
      </footer>
    </form>
  {/if}
</dialog>

<style>
  .opener, .resolver > p, .resolver > form, .resolver > .settings-actions { margin-top: var(--space-2); }
  dialog.resolver { width: min(60rem, calc(100% - 2rem)); }
  .resolver-footer { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: var(--space-2); }
  .workspace-open .resolver-footer {
    position: sticky; z-index: 1; bottom: calc(-1 * var(--space-6)); margin-inline: calc(-1 * var(--space-6));
    padding: var(--space-2) var(--space-6); border-top: var(--border-width) solid var(--color-line-2); background: var(--color-surface-3);
  }
  .resolver-footer .settings-actions { margin-inline-start: auto; }
  .resolver-footer p { margin: 0; font: var(--type-meta) var(--font-ui); }
  dialog.workspace-open { width: min(112rem, calc(100% - 1.5rem)); max-width: none; height: calc(100dvh - 1.5rem); max-height: none; box-sizing: border-box; background: var(--color-surface-1); }
  @media (max-width: 44rem) {
    dialog.workspace-open { width: 100%; height: 100dvh; max-height: 100dvh; border-radius: 0; }
  }
  @media (max-width: 38rem) {
    .workspace-open .resolver-footer { bottom: calc(-1 * var(--space-4)); margin-inline: calc(-1 * var(--space-4)); padding-inline: var(--space-4); }
    dialog.resolver { scroll-padding-block-end: 6rem; }
  }
</style>
