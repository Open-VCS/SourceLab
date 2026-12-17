<script lang="ts">
  import { deleteCIVariable, fetchCIVariables, saveCIVariable, type CIVariable, type CIVariableInput } from '$lib/api/ci-variables';
  import '$lib/ci/runner-controls.css';

  let { repoId, canConfigure }: { repoId: string; canConfigure: boolean } = $props();
  let rows = $state<CIVariable[]>([]);
  let error = $state('');
  let notice = $state('');
  let loaded = $state(false);
  let loading = $state(false);
  let busy = $state(false);
  let reload = $state(0);
  let active: AbortController | undefined;
  let editor = $state<CIVariableInput & { key: string }>();
  let editingExisting = $state(false);
  let wasHidden = $state(false);
  let replaceValue = $state(true);
  let confirmKey = $state('');
  const visibilityLabels = {
    visible: 'Visible',
    masked: 'Masked',
    masked_and_hidden: 'Masked and hidden',
  };
  const bytes = (value: string) => new TextEncoder().encode(value).length;
  const reserved = /^(SOURCELAB_|CI_|LORE_|LD_|BASH_FUNC_)|^(PATH|HOME|IFS|ENV|BASH_ENV|CDPATH|SHELLOPTS|BASHOPTS|PS4|TMPDIR|PWD|OLDPWD)$/;
  const keyError = $derived(editor && (!/^[A-Z_][A-Z0-9_]{0,127}$/.test(editor.key) || reserved.test(editor.key))
    ? 'Use uppercase letters, digits and underscores, starting with a letter or underscore. Runtime keys are reserved.'
    : editor && !editingExisting && rows.some(({ key }) => key === editor?.key) ? 'A variable with this key already exists.' : '');
  const valueError = $derived(editor && replaceValue && (
    bytes(editor.value ?? '') > 8192 ? 'Value must be at most 8 KiB of UTF-8 text.'
      : editor.visibility !== 'visible' && !editor.expand && bytes(editor.value ?? '') < 8
        ? 'Masked values require at least eight bytes.' : '') || '');
  const descriptionError = $derived(editor && bytes(editor.description ?? '') > 512 ? 'Description must be at most 512 UTF-8 bytes.' : '');

  $effect(() => {
    void reload;
    const id = repoId;
    const controller = new AbortController();
    active = controller;
    if (!canConfigure) return () => controller.abort();
    loading = true;
    error = '';
    void fetchCIVariables(id, controller.signal).then((result) => {
      if (!controller.signal.aborted) {
        rows = result;
        loaded = true;
      }
    }).catch((cause: unknown) => {
      if (!controller.signal.aborted) error = cause instanceof Error ? cause.message : 'Could not load variables.';
    }).finally(() => { if (!controller.signal.aborted) loading = false; });
    return () => controller.abort();
  });

  function dismiss() {
    editor = undefined;
    confirmKey = '';
    error = '';
  }

  function edit(row?: CIVariable) {
    error = '';
    notice = '';
    confirmKey = '';
    editingExisting = Boolean(row);
    wasHidden = row?.visibility === 'masked_and_hidden';
    replaceValue = !row;
    editor = {
      key: row?.key ?? '', kind: row?.kind ?? 'variable', visibility: row?.visibility ?? 'masked_and_hidden',
      protected: row?.protected ?? true, expand: row?.expand ?? false, description: row?.description ?? '', value: '',
    };
  }

  async function save(event: SubmitEvent) {
    event.preventDefault();
    const controller = active;
    if (!controller || !editor || busy || keyError || valueError || descriptionError) return;
    const { key, value, ...settings } = editor;
    busy = true;
    error = '';
    notice = '';
    try {
      const row = await saveCIVariable(repoId, key, { ...settings, ...(replaceValue ? { value: value ?? '' } : {}) }, controller.signal);
      if (controller.signal.aborted) return;
      rows = [...rows.filter((entry) => entry.key !== key), row].sort((left, right) => left.key.localeCompare(right.key));
      dismiss();
      notice = 'Variable saved.';
    } catch (cause) {
      if (!controller.signal.aborted) error = cause instanceof Error ? cause.message : 'Could not save this variable.';
    } finally {
      if (!controller.signal.aborted) busy = false;
    }
  }

  async function remove(key: string) {
    const controller = active;
    if (!controller || confirmKey !== key || busy) return;
    busy = true;
    error = '';
    notice = '';
    try {
      await deleteCIVariable(repoId, key, controller.signal);
      if (controller.signal.aborted) return;
      rows = rows.filter((row) => row.key !== key);
      dismiss();
      notice = 'Variable deleted.';
    } catch (cause) {
      if (!controller.signal.aborted) error = cause instanceof Error ? cause.message : 'Could not delete this variable.';
    } finally {
      if (!controller.signal.aborted) busy = false;
    }
  }
</script>

<div class="pool-content variable-settings">
  <p>Variables require a compatible shared Linux Docker runner. Kubernetes, Windows and legacy project runners do not receive these values. Existing runner permissions and access grants still apply.</p>
  <p>Masked values are redacted from ordinary runner logs, not protected from the job itself. Only run trusted pipeline code with secrets.</p>
  {#if error}<p role="alert">{error}</p>{/if}
  {#if notice}<p role="status">{notice}</p>{/if}
  {#if !canConfigure}
    <p>An active managed Lore repository is required.</p>
  {:else if loading}
    <p role="status">Loading variables…</p>
  {:else if !loaded}
    <button type="button" onclick={() => { reload += 1; }}>Try again</button>
  {:else}
    <div class="pool-actions">
      <button type="button" disabled={busy || rows.length >= 64} onclick={() => edit()}>Add variable</button>
    </div>
    {#if !rows.length && !editor}<p>No variables have been saved for this repository.</p>{/if}
    {#if rows.length}
      <ul aria-label="CI/CD variables">
        {#each rows as row (row.key)}
          <li class="pool-row variable-row">
            <div class="pool-stack">
              <strong><code>{row.key}</code></strong>
              <span class="pool-detail">{row.kind === 'file' ? 'File' : 'Variable'} · {visibilityLabels[row.visibility]}{row.protected ? ' · Protected' : ''}{row.expand ? ' · Expands references' : ''}</span>
              {#if row.description}<span>{row.description}</span>{/if}
              {#if row.visibility === 'visible'}
                <details><summary>Show value</summary><pre>{row.value || '(empty)'}</pre></details>
              {/if}
            </div>
            <div class="pool-actions">
              {#if confirmKey === row.key}
                <button type="button" disabled={busy} onclick={() => { confirmKey = ''; }}>Cancel deletion</button>
                <button type="button" disabled={busy} onclick={() => void remove(row.key)}>Delete {row.key}</button>
              {:else}
                <button type="button" disabled={busy} onclick={() => edit(row)}>Edit {row.key}</button>
                <button type="button" disabled={busy} onclick={() => { dismiss(); notice = ''; confirmKey = row.key; }}>Remove {row.key}</button>
              {/if}
            </div>
          </li>
        {/each}
      </ul>
    {/if}
    {#if editor}
      <form class="pool-card variable-editor" aria-label={editingExisting ? 'Edit variable' : 'Add variable'} onsubmit={save}>
        <h3>{editingExisting ? `Edit ${editor.key}` : 'Add variable'}</h3>
        <label>Key<input bind:value={editor.key} maxlength="128" disabled={busy || editingExisting} aria-describedby="ci-key-help" autocomplete="off" /></label>
        <p id="ci-key-help">{editor.key && keyError ? keyError : 'Example: DEPLOY_TOKEN'}</p>
        <div class="editor-field">
          <label for="ci-variable-type">Type</label>
          <select id="ci-variable-type" bind:value={editor.kind} disabled={busy}>
            <option value="variable">Variable</option><option value="file">File</option>
          </select>
        </div>
        <p>A File exposes a private temporary file path in the job environment instead of the file content.</p>
        <div class="editor-field">
          <label for="ci-variable-visibility">Visibility</label>
          <select id="ci-variable-visibility" bind:value={editor.visibility} disabled={busy || wasHidden}>
            <option value="visible">Visible</option><option value="masked">Masked</option><option value="masked_and_hidden">Masked and hidden</option>
          </select>
        </div>
        <p>Masked and hidden values cannot be revealed after saving. You can replace the value later.</p>
        <label>Description (optional)<input bind:value={editor.description} maxlength="512" disabled={busy} /></label>
        {#if descriptionError}<p>{descriptionError}</p>{/if}
        {#if editingExisting}<label class="check-row"><input type="checkbox" bind:checked={replaceValue} disabled={busy} /> Replace value</label>{/if}
        {#if replaceValue}
          <label>Value<textarea bind:value={editor.value} rows="4" disabled={busy} autocomplete="off" spellcheck="false"></textarea></label>
          {#if valueError && editor.value}<p>{valueError}</p>{/if}
        {/if}
        <label class="check-row"><input type="checkbox" bind:checked={editor.protected} disabled={busy} /> Protect variable</label>
        <p>Only sends the value for the exact currently verified protected Lore branch revision. Tags and historical revisions do not qualify.</p>
        <label class="check-row"><input type="checkbox" bind:checked={editor.expand} disabled={busy} /> Expand variable reference</label>
        <p>Use <code>$NAME</code> or <code>{'${NAME}'}</code>; <code>$$</code> means a literal dollar sign. References cannot bypass protection or visibility.</p>
        <div class="pool-actions">
          <button type="submit" disabled={busy || Boolean(keyError || valueError || descriptionError)}>{busy ? 'Saving…' : 'Save variable'}</button>
          <button type="button" disabled={busy} onclick={dismiss}>Cancel</button>
        </div>
      </form>
    {/if}
  {/if}
</div>

<style>
  .variable-settings ul { list-style: none; padding: 0; margin: 0; }
  .variable-row { min-width: 0; overflow-wrap: anywhere; }
  .variable-editor { display: grid; gap: var(--space-3); }
  .variable-editor h3, .variable-editor p { margin: 0; overflow-wrap: anywhere; }
  .variable-editor label, .editor-field { display: grid; gap: var(--space-1); min-width: 0; }
  .variable-editor label.check-row { display: flex; gap: var(--space-2); align-items: center; }
  input:not([type='checkbox']), select, textarea { min-width: 0; max-width: 100%; }
  textarea { resize: vertical; color: var(--color-ink-1); background: var(--color-surface-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); padding: var(--space-2) var(--space-3); }
  pre { white-space: pre-wrap; overflow-wrap: anywhere; max-height: 16rem; overflow-y: auto; }
</style>
