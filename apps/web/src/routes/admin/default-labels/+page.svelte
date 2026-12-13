<script lang="ts">
  import { resolve } from '$app/paths';
  import { tick } from 'svelte';
  import { deleteDefaultLabel, type DefaultLabel, listDefaultLabels, saveDefaultLabel } from '$lib/api/default-labels';
  import { authState, initialiseAuth } from '$lib/auth.svelte';

  initialiseAuth();
  let labels = $state<DefaultLabel[]>([]);
  let draft = $state<DefaultLabel>();
  let removal = $state<DefaultLabel>();
  let nameInput = $state<HTMLInputElement>();
  let newLabelButton = $state<HTMLButtonElement>();
  let confirmationButton = $state<HTMLButtonElement>();
  let returnFocus: HTMLButtonElement | undefined;
  let loading = $state(true);
  let loaded = $state(false);
  let working = $state(false);
  let error = $state('');
  let message = $state('');
  const bytes = new TextEncoder();
  const valid = $derived(draft !== undefined && bytes.encode(draft.name.trim()).length > 0 &&
    bytes.encode(draft.name.trim()).length <= 64 && bytes.encode(draft.description).length <= 255);

  $effect(() => {
    if (!authState.isAdmin) return;
    const controller = new AbortController();
    void load(controller.signal);
    return () => controller.abort();
  });

  async function load(signal?: AbortSignal) {
    loading = true;
    error = '';
    try {
      labels = await listDefaultLabels(signal);
      loaded = true;
    } catch (cause: unknown) {
      if (!signal?.aborted) error = cause instanceof Error ? cause.message : 'Could not load default labels.';
    } finally {
      if (!signal?.aborted) loading = false;
    }
  }

  async function edit(button: HTMLButtonElement, label?: DefaultLabel) {
    returnFocus = button;
    message = error = '';
    draft = label ? { ...label } : { id: '', name: '', color: '#5578d0', description: '' };
    await tick();
    nameInput?.focus();
  }

  async function markRemoval(button: HTMLButtonElement, label: DefaultLabel) {
    returnFocus = button;
    message = error = '';
    removal = label;
    await tick();
    confirmationButton?.focus();
  }

  async function cancel() {
    draft = undefined;
    removal = undefined;
    error = '';
    await tick();
    returnFocus?.focus();
  }

  async function save(event: SubmitEvent) {
    event.preventDefault();
    if (!draft || !valid || working) return;
    const { id, name, color, description } = draft;
    working = true;
    error = '';
    try {
      const result = await saveDefaultLabel({ name: name.trim(), color, description }, id || undefined);
      labels = [...labels.filter((item) => item.id !== result.id), result].sort((a, b) => a.name.localeCompare(b.name));
      draft = undefined;
      message = id ? 'Default label updated.' : 'Default label created.';
      await tick();
      returnFocus?.focus();
    } catch (cause: unknown) {
      error = cause instanceof Error ? cause.message : 'Could not save the default label.';
    } finally {
      working = false;
    }
  }

  async function remove() {
    if (!removal || working) return;
    const { id } = removal;
    working = true;
    error = '';
    try {
      await deleteDefaultLabel(id);
      labels = labels.filter((item) => item.id !== id);
      removal = undefined;
      message = 'Default label removed.';
      await tick();
      newLabelButton?.focus();
    } catch (cause: unknown) {
      error = cause instanceof Error ? cause.message : 'Could not remove the default label.';
    } finally {
      working = false;
    }
  }
</script>

<svelte:head><title>Default labels · SourceLab</title></svelte:head>

<section class="catalogue" aria-labelledby="default-labels-title">
  <header>
    <p class="eyebrow">Instance administration</p>
    <h1 id="default-labels-title">Default labels</h1>
    <p>Give new repositories a starting set of issue labels. Editing this list never changes existing repository labels or assignments.</p>
    {#if authState.isAdmin}
      <a href={resolve('/admin/repositories')}>Back to repository administration</a>
    {/if}
  </header>
  {#if authState.isLoading}
    <p role="status">Checking your session…</p>
  {:else if !authState.isAdmin}
    <p role="alert">Only an instance administrator can manage default labels.</p>
  {:else}
    {#if error}<p role="alert">{error}</p>{/if}
    {#if message}<p role="status">{message}</p>{/if}
    {#if loading}<p role="status">Loading default labels…</p>
    {:else if !loaded}<button type="button" onclick={() => void load()}>Try again</button>
    {:else}
      <div class="panel">
        <div class="panel-heading">
          <h2>Labels <span class="count">{labels.length}</span></h2>
          <button bind:this={newLabelButton} type="button" disabled={Boolean(draft || removal)} onclick={(event) => void edit(event.currentTarget)}>New label</button>
        </div>
        {#if draft}
          <form onsubmit={save}>
            <h3>{draft.id ? 'Edit default label' : 'Create default label'}</h3>
            <div class="fields">
              <label for="template-name">Name</label>
              <input bind:this={nameInput} id="template-name" bind:value={draft.name} maxlength="64" required disabled={working} />
              <label for="template-color">Color</label>
              <input id="template-color" type="color" bind:value={draft.color} disabled={working} />
              <label for="template-description">Description <span>(optional)</span></label>
              <textarea id="template-description" rows="2" maxlength="255" bind:value={draft.description} disabled={working}></textarea>
            </div>
            <div class="actions">
              <button type="submit" disabled={!valid || working}>Save label</button>
              <button type="button" disabled={working} onclick={() => void cancel()}>Cancel</button>
            </div>
          </form>
        {/if}
        {#if removal}
          <div class="confirmation">
            <p>Remove <strong>{removal.name}</strong> from the defaults? Existing repositories keep their copies.</p>
            <div class="actions">
              <button bind:this={confirmationButton} type="button" disabled={working} onclick={() => void remove()}>Remove default label</button>
              <button type="button" disabled={working} onclick={() => void cancel()}>Cancel</button>
            </div>
          </div>
        {/if}
        {#if labels.length === 0}
          <p class="empty">No default labels yet.</p>
        {:else}
          <ul class="label-list">
            {#each labels as label (label.id)}
              <li>
                <div>
                  <span class="label-name"><span class="color" style:background={label.color}></span>{label.name}</span>
                  {#if label.description}<p>{label.description}</p>{/if}
                </div>
                <div class="actions">
                  <button type="button" aria-label={`Edit ${label.name}`} disabled={Boolean(draft || removal)} onclick={(event) => void edit(event.currentTarget, label)}>Edit</button>
                  <button type="button" aria-label={`Remove ${label.name}`} disabled={Boolean(draft || removal)} onclick={(event) => void markRemoval(event.currentTarget, label)}>Remove</button>
                </div>
              </li>
            {/each}
          </ul>
        {/if}
      </div>
    {/if}
  {/if}
</section>

<style>
  .catalogue { display: grid; gap: var(--space-4); padding: var(--space-6); min-width: 0; }
  h1, h2, h3, p { margin: 0; }
  header, form, .confirmation { display: grid; gap: var(--space-3); }
  header > p, .label-list p, label span { color: var(--color-ink-2); }
  .eyebrow { font: var(--type-caption) var(--font-ui); }
  a { justify-self: start; color: var(--color-signal-1); }
  .panel { border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); background: var(--color-surface-1); overflow: hidden; }
  .panel-heading, li { display: flex; justify-content: space-between; gap: var(--space-3); align-items: center; padding: var(--space-3); }
  .panel-heading { background: var(--color-surface-2); }
  .panel-heading h2 { font: var(--type-body) var(--font-ui); font-weight: 650; }
  .count { margin-inline-start: var(--space-2); color: var(--color-ink-2); }
  .empty, form, .confirmation { padding: var(--space-3); }
  .label-list { margin: 0; padding: 0; list-style: none; }
  li { border-top: var(--border-width) solid var(--color-line-1); }
  li > div:first-child { min-width: 0; overflow-wrap: anywhere; }
  .label-name { display: flex; gap: var(--space-2); align-items: center; font-weight: 650; }
  .color { flex: 0 0 auto; width: .8rem; height: .8rem; border-radius: 50%; border: var(--border-width) solid var(--color-line-1); }
  .fields { display: grid; gap: var(--space-2); max-width: 36rem; }
  .fields input, textarea { min-width: 0; }
  button { padding: var(--space-2) var(--space-3); }
  .actions { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  @media (max-width: 640px) {
    .catalogue { padding: var(--space-3); }
    li { align-items: start; flex-direction: column; }
  }
</style>
