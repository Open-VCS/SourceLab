<script lang="ts">
  import { tick } from 'svelte';
  import {
    getIssueFieldSettings, issueFieldKindLabels, saveIssueFieldDefinition,
    type IssueFieldDefinition, type IssueFieldDefinitionInput, type IssueFieldKind, type IssueFieldSettings,
  } from '$lib/api/issue-fields';
  import { RequestStatusError } from '$lib/api/request';
  import SettingsSection from '../SettingsSection.svelte';

  const { repositoryId }: { repositoryId: string } = $props();
  type ChoiceDraft = { key: number; id?: string; label: string; archived: boolean };
  type Draft = {
    id?: string; revision?: number; name: string; kind: IssueFieldKind; archived: boolean; choices: ChoiceDraft[];
  };
  let view = $state.raw<IssueFieldSettings>();
  let draft = $state<Draft>();
  let loading = $state(true);
  let busy = $state(false);
  let stale = $state(false);
  let message = $state('');
  let error = $state('');
  let controller: AbortController | undefined;
  let nextKey = 0;
  let nameInput = $state<HTMLInputElement>();
  let archiveInput = $state<HTMLInputElement>();
  let addButton = $state<HTMLButtonElement>();
  let listElement = $state<HTMLUListElement>();
  let opener: HTMLButtonElement | undefined;

  const accessLost = (cause: unknown) => cause instanceof RequestStatusError && [401, 403, 404].includes(cause.status);
  const problem = (cause: unknown) => cause instanceof Error ? cause.message : 'The issue field request failed.';
  const fieldTypes = Object.entries(issueFieldKindLabels) as [IssueFieldKind, string][];
  const atLimit = $derived(Boolean(view && view.fields.length >= view.limit));

  async function load(signal: AbortSignal) {
    loading = true;
    error = '';
    message = '';
    stale = false;
    draft = undefined;
    try {
      const latest = await getIssueFieldSettings(repositoryId, signal);
      if (!signal.aborted) view = latest;
    } catch (cause) {
      if (signal.aborted) return;
      if (accessLost(cause)) view = undefined;
      error = problem(cause);
      stale = true;
    } finally {
      if (!signal.aborted) loading = false;
    }
  }

  $effect(() => {
    const scope = new AbortController();
    controller = scope;
    void load(scope.signal);
    return () => scope.abort();
  });

  async function edit(event: MouseEvent, field?: IssueFieldDefinition) {
    if (!view?.can_edit || loading || stale || busy || (!field && atLimit)) return;
    opener = event.currentTarget instanceof HTMLButtonElement ? event.currentTarget : undefined;
    error = '';
    message = '';
    draft = field ? {
      id: field.id, revision: field.revision, name: field.name, kind: field.kind, archived: field.archived,
      choices: field.choices.map((choice) => ({ ...choice, key: nextKey++ })),
    } : { name: '', kind: 'text', archived: false, choices: [] };
    await tick();
    if (field?.archived) archiveInput?.focus();
    else nameInput?.focus();
  }

  async function endEdit(savedID?: string) {
    draft = undefined;
    await tick();
    if (savedID && listElement) {
      const edited = [...listElement.querySelectorAll<HTMLButtonElement>('button[data-field]')].find((button) => button.dataset.field === savedID);
      if (edited) { edited.focus(); return; }
    }
    if (opener?.isConnected) opener.focus();
    else addButton?.focus();
  }

  function addChoice() {
    if (!draft || !view || draft.choices.length >= view.choice_limit) return;
    draft.choices.push({ key: nextKey++, label: '', archived: false });
  }

  function dropNewChoice(choice: ChoiceDraft) {
    if (draft && !choice.id) draft.choices = draft.choices.filter(({ key }) => key !== choice.key);
  }

  async function save(event: SubmitEvent) {
    event.preventDefault();
    const scope = controller;
    const record = draft;
    if (!scope || !record || !view?.can_edit || loading || stale || busy) return;
    const input: IssueFieldDefinitionInput = {
      name: record.name,
      ...(record.id ? { archived: record.archived, revision: record.revision } : { kind: record.kind }),
      choices: record.kind === 'select' ? record.choices.map(({ id, label, archived }) => ({ id, label, archived })) : [],
    };
    error = '';
    message = '';
    busy = true;
    let success: string | undefined;
    try {
      const field = await saveIssueFieldDefinition(repositoryId, input, record.id);
      if (scope.signal.aborted || !view) return;
      const fields = [...view.fields.filter(({ id }) => id !== field.id), field].sort((a, b) => a.name.localeCompare(b.name));
      view = { ...view, fields };
      message = record.id ? 'Issue field saved.' : 'Issue field added.';
      success = field.id;
    } catch (cause) {
      if (scope.signal.aborted) return;
      error = problem(cause);
      if (accessLost(cause)) {
        view = undefined;
        draft = undefined;
        stale = true;
      } else if (cause instanceof RequestStatusError && cause.status === 409) {
        stale = true;
      }
    } finally {
      if (!scope.signal.aborted) {
        busy = false;
        if (success) await endEdit(success);
      }
    }
  }
</script>

<SettingsSection id="custom-issue-fields" title="Issue fields">
  <p class="section-intro">Fields are optional and separate from issue status, labels and milestones. Archiving preserves earlier values and choices.</p>
  {#if loading}<p role="status">Loading issue fields…</p>{/if}
  {#if error}<p class="message message--error" role="alert">{error}</p>{/if}
  {#if message}<p class="message message--ok" role="status">{message}</p>{/if}
  {#if stale}
    <button type="button" class="button" onclick={() => { if (controller) void load(controller.signal); }}>Reload field settings</button>
  {/if}
  {#if view}
    {#if view.restriction}<p class="section-intro">{view.restriction}</p>{/if}
    {#if view.fields.length}
      <ul class="field-list" bind:this={listElement} aria-label="Saved issue fields">
        {#each view.fields as field (field.id)}
          <li>
            <span><strong>{field.name}</strong> · {issueFieldKindLabels[field.kind]}{field.archived ? ' · Archived' : ''}</span>
            {#if view.can_edit}
              <button type="button" class="button" data-field={field.id} aria-label={`Edit ${field.name}`} disabled={busy || loading || stale || Boolean(draft)} onclick={(event) => void edit(event, field)}>Edit</button>
            {/if}
          </li>
        {/each}
      </ul>
    {:else}
      <p class="section-intro">No custom issue fields have been defined.</p>
    {/if}
    {#if view.can_edit && !draft}
      <button type="button" class="button button--primary" bind:this={addButton} disabled={busy || loading || stale || atLimit} onclick={(event) => void edit(event)}>Add field</button>
      {#if atLimit}<p class="section-intro">This repository has reached the limit of {view.limit} issue fields, including archived fields.</p>{/if}
    {/if}
  {/if}
  {#if draft && view?.can_edit}
    <form aria-label={draft.id ? 'Edit issue field' : 'New issue field'} class="settings-form" onsubmit={save}>
      <label class="field">
        <span>Field name</span>
        <input type="text" bind:this={nameInput} bind:value={draft.name} maxlength="80" required disabled={busy || loading || stale} />
      </label>
      {#if draft.id}
        <p class="section-intro">Field type: {issueFieldKindLabels[draft.kind]} (cannot be changed).</p>
        <label class="check"><input type="checkbox" bind:this={archiveInput} bind:checked={draft.archived} disabled={busy || loading || stale} /> Archive this field</label>
      {:else}
        <label class="field">
          <span>Field type</span>
          <select bind:value={draft.kind} disabled={busy || loading || stale}>
            {#each fieldTypes as [value, label] (value)}<option {value}>{label}</option>{/each}
          </select>
        </label>
      {/if}
      {#if draft.kind === 'select'}
        <fieldset class="choice-fields" disabled={busy || loading || stale}>
          <legend>Single-select choices</legend>
          <p class="section-intro">Archived choices remain visible on issues where they were already selected.</p>
          {#each draft.choices as choice, index (choice.key)}
            <div class="choice">
              <label class="field"><span>Choice {index + 1} label</span><input type="text" bind:value={choice.label} maxlength="60" required /></label>
              {#if choice.id}
                <label class="check"><input type="checkbox" bind:checked={choice.archived} /> Archive choice {index + 1}</label>
              {:else}
                <button type="button" class="button" onclick={() => dropNewChoice(choice)} aria-label={`Remove new choice ${index + 1}`}>Remove</button>
              {/if}
            </div>
          {/each}
          <button type="button" class="button" disabled={draft.choices.length >= view.choice_limit} onclick={addChoice}>Add choice</button>
        </fieldset>
      {/if}
      <div class="actions">
        <button type="button" class="button" disabled={busy} onclick={() => void endEdit()}>Cancel</button>
        <button type="submit" class="button button--primary" disabled={busy || loading || stale || (draft.kind === 'select' && !draft.archived && !draft.choices.some(({ archived }) => !archived))}>{busy ? 'Saving…' : 'Save field definition'}</button>
      </div>
    </form>
  {/if}
</SettingsSection>

<style>
  .field-list { list-style: none; display: grid; gap: var(--space-2); padding: 0; margin: var(--space-3) 0; }
  .field-list li { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: var(--space-2); border-bottom: var(--border-width) solid var(--color-line-1); padding-block: var(--space-2); }
  .field-list span { min-width: 0; overflow-wrap: anywhere; }
  form { margin-top: var(--space-4); }
  .choice-fields { border: 0; margin: 0; padding: 0; min-width: 0; }
  .choice-fields legend { font: 650 var(--type-subheading) var(--font-ui); }
  .choice { display: grid; gap: var(--space-2); margin-block: var(--space-3); }
  .choice button { justify-self: start; }
</style>
