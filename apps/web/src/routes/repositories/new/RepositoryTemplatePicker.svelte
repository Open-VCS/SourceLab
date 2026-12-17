<script lang="ts">
  import { onMount } from 'svelte';
  import { searchRepositoryTemplates, type RepositoryTemplatePage } from '$lib/api/repository-templates';
  import { dismissOnBackdrop } from '$lib/components/dismiss-on-backdrop';

  let { onchoose, onclose }: { onchoose: (id: string) => void; onclose: () => void } = $props();

  let dialog: HTMLDialogElement;
  let searchInput: HTMLInputElement;
  let contentHeading: HTMLHeadingElement;
  let query = $state('');
  let appliedQuery = $state('');
  let cursors = $state(['']);
  let result = $state<RepositoryTemplatePage>();
  let loading = $state(true);
  let error = $state('');
  let pending: AbortController | undefined;

  onMount(() => {
    dialog.showModal();
    searchInput.focus();
    void load();
    return () => pending?.abort();
  });

  async function load(restoreFocus = false): Promise<void> {
    pending?.abort();
    const controller = new AbortController();
    pending = controller;
    error = '';
    result = undefined;
    loading = true;
    try {
      const page = await searchRepositoryTemplates(appliedQuery, cursors.at(-1) ?? '', controller.signal);
      if (!controller.signal.aborted) result = page;
    } catch (reason) {
      if (!controller.signal.aborted) error = reason instanceof Error ? reason.message : 'Could not load templates.';
    } finally {
      if (!controller.signal.aborted) {
        loading = false;
        if (restoreFocus) contentHeading.focus();
      }
    }
  }

  function search(event: SubmitEvent): void {
    event.preventDefault();
    appliedQuery = query.trim();
    cursors = [''];
    void load(true);
  }

  function next(after: string): void {
    cursors = [...cursors, after];
    void load(true);
  }

  function previous(): void {
    cursors = cursors.slice(0, -1);
    void load(true);
  }

  function choose(id: string): void {
    dialog.close();
    onchoose(id);
  }
</script>

<dialog bind:this={dialog} use:dismissOnBackdrop {onclose} aria-labelledby="repository-template-picker-title">
  <h2 id="repository-template-picker-title">Choose a repository template</h2>
  <p>Find a public repository shared as a template. SourceLab verifies the exact revision after you choose it.</p>
  <form class="search" onsubmit={search}>
    <label for="repository-template-query">Search public templates</label>
    <div class="search-controls">
      <input id="repository-template-query" type="search" maxlength="100" bind:this={searchInput} bind:value={query} />
      <button class="button button--secondary" type="submit">Search</button>
    </div>
  </form>
  <section aria-labelledby="repository-template-results">
    <h3 id="repository-template-results" bind:this={contentHeading} tabindex="-1">Templates</h3>
    {#if loading}
      <p role="status">Loading templates…</p>
    {:else if error}
      <p role="alert">{error}</p>
      <button class="button button--secondary" type="button" onclick={() => void load(true)}>Retry loading templates</button>
    {:else if result}
      {#if result.items.length}
        <ul>
          {#each result.items as item (item.id)}
            <li><button class="button button--secondary template-choice" type="button" onclick={() => choose(item.id)}>{item.owner}/{item.slug}</button></li>
          {/each}
        </ul>
      {:else}
        <p role="status">{cursors.length > 1 || result.next_after ? 'No templates on this page.' : appliedQuery ? 'No public templates match this search.' : 'No shared public templates are available.'}</p>
      {/if}
      {#if cursors.length > 1 || result.next_after}
        <nav aria-label="Template pages">
          <button class="button button--secondary" type="button" disabled={cursors.length <= 1} onclick={previous}>Previous</button>
          <span>Page {cursors.length}</span>
          <button class="button button--secondary" type="button" disabled={!result.next_after} onclick={() => { if (result?.next_after) next(result.next_after); }}>Next</button>
        </nav>
      {/if}
    {/if}
  </section>
  <div class="actions">
    <button class="button button--secondary" type="button" onclick={() => dialog.close()}>Cancel</button>
  </div>
</dialog>

<style>
  dialog {
    width: min(32rem, calc(100% - 2rem)); max-height: calc(100dvh - 2rem);
    box-sizing: border-box; padding: var(--space-4); border: var(--border-width) solid var(--color-line-1);
    border-radius: var(--radius-panel); background: var(--color-surface-2); color: var(--color-ink-1);
  }
  dialog::backdrop { background: rgb(0 0 0 / 55%); }
  h2, h3, p { margin: 0 0 var(--space-2); overflow-wrap: anywhere; }
  h2, h3 { font: 650 var(--type-subheading) var(--font-ui); }
  p { color: var(--color-ink-2); }
  .search, section { display: grid; gap: var(--space-2); margin-block: var(--space-3); min-width: 0; }
  .search-controls { display: flex; align-items: center; gap: var(--space-2); }
  input {
    flex: 1; min-width: 0; min-height: 2.5rem; padding: var(--space-2) var(--space-3);
    color: var(--color-ink-1); background: var(--color-surface-1); font: inherit;
    border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control);
  }
  ul { display: grid; gap: var(--space-2); margin: 0; padding: 0; list-style: none; }
  .template-choice { width: 100%; text-align: start; white-space: normal; overflow-wrap: anywhere; }
  nav, .actions { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: var(--space-2); }
  .actions { justify-content: end; }
</style>
