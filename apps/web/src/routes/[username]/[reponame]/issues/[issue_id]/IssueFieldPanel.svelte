<script lang="ts">
  import { tick } from 'svelte';
  import {
    displayedIssueField, getIssueFields, issueFieldIntegerLimit, saveIssueFieldValue,
    type IssueFields, type IssueFieldValue,
  } from '$lib/api/issue-fields';
  import { RequestStatusError } from '$lib/api/request';
  import { instanceInfo } from '$lib/instance-info.svelte';

  const { repositoryId, issueId }: { repositoryId: string; issueId: string } = $props();
  let view = $state.raw<IssueFields>();
  let scope: AbortController | undefined;
  let generation = 0;
  let editing = $state('');
  let input = $state('');
  let number = $state<number>();
  let busy = $state(false);
  let loading = $state(false);
  let reloadNeeded = $state(false);
  let status = $state('');
  let error = $state('');
  let fieldInput = $state<HTMLInputElement | HTMLSelectElement>();
  let section = $state<HTMLElement>();
  const visibleRestriction = $derived(instanceInfo.readOnly ? 'This SourceLab instance is read-only.' : (view?.restriction ?? ''));

  const inaccessible = (cause: unknown) => cause instanceof RequestStatusError && [401, 403, 404].includes(cause.status);
  const message = (cause: unknown) => cause instanceof Error ? cause.message : 'Could not load issue fields.';

  async function load(request: AbortController) {
    const current = ++generation;
    loading = true;
    error = '';
    reloadNeeded = false;
    status = '';
    editing = '';
    try {
      const fresh = await getIssueFields(repositoryId, issueId, request.signal);
      if (!request.signal.aborted && current === generation) view = fresh;
    } catch (cause) {
      if (request.signal.aborted || current !== generation) return;
      if (inaccessible(cause)) view = undefined;
      else {
        if (cause instanceof RequestStatusError && cause.status === 409) view = undefined;
        reloadNeeded = true;
        error = message(cause);
      }
    } finally {
      if (!request.signal.aborted && current === generation) loading = false;
    }
  }

  $effect(() => {
    const request = new AbortController();
    scope = request;
    void load(request);
    return () => request.abort();
  });

  async function edit(field: IssueFieldValue) {
    if (!view?.can_edit || visibleRestriction || field.definition.archived || busy || loading || reloadNeeded) return;
    editing = field.definition.id;
    number = typeof field.value === 'number' ? field.value : undefined;
    input = field.value === null ? '' : String(field.value);
    error = '';
    status = '';
    await tick();
    fieldInput?.focus();
  }

  async function endEdit() {
    const fieldID = editing;
    editing = '';
    await tick();
    const opener = [...(section?.querySelectorAll<HTMLButtonElement>('button[data-field]') ?? [])]
      .find((button) => button.dataset.field === fieldID);
    (opener ?? section)?.focus();
  }

  async function save(field: IssueFieldValue, clear: boolean) {
    if (!scope || !view?.can_edit || visibleRestriction || field.definition.archived || busy || loading || reloadNeeded) return;
    const current = generation;
    const request = scope;
    let value: IssueFieldValue['value'] = null;
    if (!clear) {
      if (field.definition.kind === 'integer') {
        if (number === undefined) return;
        value = number;
      } else if (field.definition.kind === 'boolean') {
        if (input !== 'true' && input !== 'false') return;
        value = input === 'true';
      } else {
        if (!input.trim()) return;
        value = input;
      }
    }
    busy = true;
    error = '';
    status = '';
    let saved = false;
    try {
      const updated = await saveIssueFieldValue(repositoryId, issueId, field, value);
      if (request.signal.aborted || current !== generation || !view) return;
      view = { ...view, fields: view.fields.map((entry) => entry.definition.id === field.definition.id ? updated : entry) };
      status = clear ? 'Field cleared.' : 'Field saved.';
      saved = true;
    } catch (cause) {
      if (request.signal.aborted || current !== generation) return;
      if (inaccessible(cause)) {
        view = undefined;
        editing = '';
        error = 'Your access changed. Refresh to check which issue fields are available.';
        reloadNeeded = true;
      } else {
        error = message(cause);
        reloadNeeded = cause instanceof RequestStatusError && cause.status === 409;
      }
    } finally {
      if (!request.signal.aborted && current === generation) {
        busy = false;
        if (saved) await endEdit();
      }
    }
  }
</script>

{#if view?.fields.length || error}
  <section bind:this={section} tabindex="-1" aria-labelledby="issue-fields-heading">
    <h2 id="issue-fields-heading">Issue fields</h2>
    {#if visibleRestriction && view?.fields.length}<p class="hint">{visibleRestriction}</p>{/if}
    {#if loading && view}<p class="hint" role="status">Reloading issue fields…</p>{/if}
    {#if error}<p class="hint" role="status">{error}</p>{/if}
    {#if status}<p class="hint" role="status">{status}</p>{/if}
    {#if reloadNeeded}
      <button type="button" onclick={() => { if (scope) void load(scope); }}>Reload issue fields</button>
    {/if}
    {#each view?.fields ?? [] as field (field.definition.id)}
      {@const definition = field.definition}
      <div class="entry">
        <h3>{definition.name}{definition.archived ? ' (archived field)' : ''}</h3>
        {#if editing === definition.id}
          <form onsubmit={(event) => { event.preventDefault(); void save(field, false); }}>
            {#if definition.kind === 'boolean'}
              <select aria-label={definition.name} bind:this={fieldInput} bind:value={input} required disabled={busy || loading || reloadNeeded}>
                <option value="">Select a value</option><option value="true">Yes</option><option value="false">No</option>
              </select>
            {:else if definition.kind === 'select'}
              <select aria-label={definition.name} bind:this={fieldInput} bind:value={input} required disabled={busy || loading || reloadNeeded}>
                <option value="">Select a choice</option>
                {#each definition.choices as choice (choice.id)}
                  {#if !choice.archived || choice.id === field.value}
                    <option value={choice.id} disabled={choice.archived}>{choice.label}{choice.archived ? ' (archived choice)' : ''}</option>
                  {/if}
                {/each}
              </select>
            {:else if definition.kind === 'integer'}
              <input aria-label={definition.name} bind:this={fieldInput} type="number" step="1"
                min={-issueFieldIntegerLimit} max={issueFieldIntegerLimit} bind:value={number} required disabled={busy || loading || reloadNeeded} />
            {:else if definition.kind === 'date'}
              <input aria-label={definition.name} bind:this={fieldInput} type="date" min="0001-01-01" max="9999-12-31"
                bind:value={input} required disabled={busy || loading || reloadNeeded} />
            {:else}
              <input aria-label={definition.name} bind:this={fieldInput} type="text" maxlength="240" bind:value={input}
                required disabled={busy || loading || reloadNeeded} />
            {/if}
            <div class="actions">
              <button type="submit" disabled={busy || loading || reloadNeeded || (definition.kind === 'select' && !definition.choices.some((choice) => choice.id === input && !choice.archived))}>Save field</button>
              {#if field.value !== null}
                <button type="button" disabled={busy || loading || reloadNeeded} onclick={() => void save(field, true)}>Clear field</button>
              {/if}
              <button type="button" disabled={busy} onclick={() => void endEdit()}>Cancel</button>
            </div>
          </form>
        {:else}
          <div class="value">
            <p>{displayedIssueField(field)}</p>
            {#if view?.can_edit && !visibleRestriction && !definition.archived}
              <button type="button" aria-label={`Edit ${definition.name}`} data-field={definition.id} disabled={busy || loading || reloadNeeded} onclick={() => void edit(field)}>Edit</button>
            {/if}
          </div>
        {/if}
      </div>
    {/each}
  </section>
{/if}

<style>
  section, .entry, form { display: grid; gap: var(--space-2); min-width: 0; }
  h2, h3, p { margin: 0; overflow-wrap: anywhere; }
  h2 { font: 650 var(--type-subheading) var(--font-ui); }
  h3 { font: 600 var(--type-meta) var(--font-ui); }
  .entry { padding-block: var(--space-2); border-top: var(--border-width) solid var(--color-line-1); }
  .value, .actions { display: flex; align-items: center; flex-wrap: wrap; gap: var(--space-2); }
  .value p { flex: 1; min-width: 5rem; }
  .hint, .value { color: var(--color-ink-2); }
  input, select, button { min-width: 0; max-width: 100%; padding: var(--space-1) var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-2); color: var(--color-ink-1); }
</style>
