<script lang="ts">
  import { onDestroy, tick } from 'svelte';
  import {
    previewPullConflicts, savePullResolutions, type ConflictPreview, type PullConflictReport,
  } from '$lib/api/pull-conflicts';
  import { isRequestAccessDenied, RequestStatusError } from '$lib/api/request';
  import type { WorkPullDetail } from '$lib/api/work';
  import { dismissOnBackdrop } from '$lib/components/dismiss-on-backdrop';

  let { pull, report, onSaved }: {
    pull: WorkPullDetail;
    report: PullConflictReport;
    onSaved: () => Promise<void>;
  } = $props();
  const uid = $props.id();
  let dialog: HTMLDialogElement;
  let preview = $state<ConflictPreview>();
  let edits = $state<(string | null)[]>([]);
  let index = $state(0);
  let loading = $state(false);
  let saving = $state(false);
  let blocked = $state(false);
  let discarding = $state(false);
  let error = $state('');
  let request: AbortController | undefined;
  const file = $derived(preview?.files[index]);
  const edited = $derived(edits.filter((text) => text !== null).length);
  const ready = $derived(preview && edited === preview.files.length && !saving && !blocked);
  const staleMessage = 'The reviewed revisions have changed. Close this editor and refresh the pull request before resolving conflicts.';
  onDestroy(() => request?.abort());

  function clear() {
    request?.abort();
    preview = undefined;
    edits = [];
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
      edits = snapshot.files.map(() => null);
    } catch (cause) {
      if (!controller.signal.aborted) error = cause instanceof Error ? cause.message : 'Could not load the conflicted files.';
    } finally {
      if (!controller.signal.aborted) loading = false;
    }
  }

  async function dismiss(event?: Event) {
    event?.preventDefault();
    if (saving) return;
    if (edited) {
      discarding = true;
      await tick();
      dialog.querySelector<HTMLButtonElement>('[data-keep]')?.focus();
    } else dialog.close();
  }

  async function save() {
    if (!ready || !preview) return;
    const contents = edits.filter((text): text is string => text !== null);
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
        edits = [];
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
<dialog bind:this={dialog} use:dismissOnBackdrop aria-labelledby="{uid}-title" class="settings-controls settings-dialog overlay-glass resolver"
  oncancel={dismiss} onclose={clear}>
  <h2 id="{uid}-title">Resolve conflicts</h2>
  {#if discarding}
    <p>Discard your unsaved resolutions?</p>
    <div class="settings-actions">
      <button type="button" data-keep onclick={() => discarding = false}>Keep editing</button>
      <button type="button" onclick={() => dialog.close()}>Discard edits</button>
    </div>
  {:else}
    <p>Save the resolved files to <code>{pull.source_branch}</code>. This does not merge the pull request or change <code>{pull.target_branch}</code>.</p>
    {#if error}<p role="alert">{error}</p>{/if}
    {#if loading}<p role="status">Loading conflicted files…</p>{/if}
    <form onsubmit={(event) => { event.preventDefault(); void save(); }}>
      {#if preview && file}
        <label for="{uid}-file">Conflicted file</label>
        <select id="{uid}-file" bind:value={index} disabled={saving}>
          {#each preview.files as item, i (item.path)}<option value={i}>{item.path}</option>{/each}
        </select>
        <div class="sides">
          {#each ['source', 'target'] as side}
            {@const isSource = side === 'source'}
            {@const text = isSource ? file.source : file.target}
            <section aria-label={isSource ? 'Source version' : 'Target version'}>
              <h3>{isSource ? 'Source' : 'Target'}: <code>{isSource ? pull.source_branch : pull.target_branch}</code></h3>
              <textarea aria-label={isSource ? 'Source text' : 'Target text'} readonly rows="5" value={text} spellcheck="false"></textarea>
              <button type="button" disabled={blocked || saving} onclick={() => edits[index] = text}>Use {side}</button>
            </section>
          {/each}
        </div>
        <label for="{uid}-resolution">Resolved content for {file.path}</label>
        <textarea id="{uid}-resolution" value={edits[index] ?? ''} rows="8" spellcheck="false" readonly={saving || blocked}
          placeholder="Choose a side above or enter the final file contents."
          oninput={(event) => edits[index] = event.currentTarget.value}></textarea>
        {#if edits[index] === null}<button type="button" disabled={saving || blocked} onclick={() => edits[index] = ''}>Use empty file</button>{/if}
        <p role="status">{edited} of {preview.files.length} files resolved</p>
      {/if}
      <div class="settings-actions">
        <button type="button" disabled={saving} onclick={() => dismiss()}>Cancel</button>
        {#if preview}<button type="submit" disabled={!ready}>{saving ? 'Saving…' : 'Save resolutions'}</button>{/if}
      </div>
    </form>
  {/if}
</dialog>

<style>
  .opener, .resolver > p, .resolver > form, .resolver > .settings-actions { margin-top: var(--space-2); }
  dialog.resolver { width: min(60rem, calc(100% - 2rem)); }
  .sides { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 20rem), 1fr)); gap: var(--space-3); }
  .sides section { min-width: 0; }
  h3 { margin: var(--space-1) 0; font: 600 var(--type-meta) var(--font-ui); }
  textarea { font: var(--type-meta) var(--font-mono); tab-size: 4; }
  textarea { width: 100%; box-sizing: border-box; }
</style>
