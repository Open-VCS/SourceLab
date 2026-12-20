<script lang="ts">
  let { label, query, onSearch }: {
    label: string;
    query: string;
    onSearch: (value: string) => void;
  } = $props();

  let input: HTMLInputElement;
  let draft = $derived(query);
  const tooLong = $derived(new TextEncoder().encode(draft.trim()).length > 256);

  function submit(event: SubmitEvent): void {
    event.preventDefault();
    if (tooLong) {
      input.focus();
      return;
    }
    draft = draft.trim();
    onSearch(draft);
  }

  function clear(): void {
    draft = '';
    onSearch('');
    input.focus();
  }
</script>

<search aria-label="Repository">
  <form onsubmit={submit}>
    <input type="search" name="q" aria-label={label} placeholder={label}
      bind:this={input} bind:value={draft} aria-invalid={tooLong}
      oninput={(event) => { if (!event.currentTarget.value && query) onSearch(''); }} />
    <button type="submit">Search</button>
    {#if query}
      <button type="button" aria-label="Clear search" onclick={clear}>Clear</button>
    {/if}
    {#if tooLong}
      <p role="alert">Shorten your search to 256 UTF-8 bytes or fewer.</p>
    {/if}
  </form>
</search>

<style>
  search { min-width: 0; flex: 2 1 20rem; }
  form { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  input, button {
    min-width: 0; min-height: 36px; padding: var(--space-1) var(--space-3);
    border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control);
    color: var(--color-ink-1); background: var(--color-surface-1); font: var(--type-meta) var(--font-ui);
  }
  input { flex: 1 1 10rem; }
  button { cursor: pointer; font-weight: 600; }
  button:hover { background: var(--color-surface-3); }
  :is(button, input):focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: 2px; }
  p { margin: 0; flex-basis: 100%; color: var(--color-status-error); }
  @media (max-width: 640px), (pointer: coarse) {
    search { flex-basis: auto; }
    input, button { min-height: 44px; }
  }
  @media (max-width: 480px) {
    input { flex-basis: 100%; }
    button { flex: 1; }
  }
</style>
