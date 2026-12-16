<script lang="ts">
  import { untrack } from 'svelte';

  import {
    ConfigurationHistoryAccessError,
    fetchConfigurationHistory,
    type ConfigurationHistory,
    type HistoryFilters,
  } from '$lib/api/configuration-history';

  let { revision }: { revision: string } = $props();

  let open = $state(false);
  let entries = $state<ConfigurationHistory['entries']>();
  let nextBefore = $state<string>();
  let loading = $state(false);
  let error = $state('');
  let requestSequence = 0;
  const emptyFilters: HistoryFilters = { outcome: '', from: '', through: '', setting_key: '' };
  let draft = $state<HistoryFilters>({...emptyFilters});
  let applied = $state<HistoryFilters>({...emptyFilters});
  const filtered = $derived(Boolean(applied.outcome || applied.from || applied.through || applied.setting_key));

  function setFilters(filters: HistoryFilters) {
    applied = {...filters, setting_key: filters.setting_key.trim()};
    entries = undefined;
    nextBefore = undefined;
    void load();
  }

  const outcomes = {
    saved: 'Saved',
    pending: 'Not confirmed',
    unconfirmed: 'Write unconfirmed',
  };
  const sources = {
    configuration_api: 'Configuration API',
    compatibility_api: 'Compatibility settings API',
  };
  const dateFormat = new Intl.DateTimeFormat(undefined, {
    dateStyle: 'medium',
    timeZone: 'UTC',
    timeStyle: 'short',
  });

  async function load(before?: string): Promise<void> {
    const seq = ++requestSequence;
    loading = true;
    error = '';
    try {
      const page = await fetchConfigurationHistory(applied, before);
      if (seq !== requestSequence) return;
      entries = before ? [...(entries ?? []), ...page.entries] : page.entries;
      nextBefore = page.next_before;
    } catch (err) {
      if (seq !== requestSequence) return;
      if (err instanceof ConfigurationHistoryAccessError) {
        entries = undefined;
        nextBefore = undefined;
      }
      error = err instanceof Error ? err.message : 'Unable to load configuration history.';
    } finally {
      if (seq === requestSequence) loading = false;
    }
  }

  $effect(() => {
    if (open && revision) untrack(() => void load());
  });
</script>

<details bind:open>
  <summary>Configuration change history</summary>
  <div class="history" aria-busy={loading}>
    <p>Shows validated configuration changes saved or attempted through SourceLab’s administration APIs. Direct TOML and environment edits are not recorded. Setting values are never stored here. Under Logging, you can set retention for confirmed saves only. Pending and unconfirmed writes are kept.</p>
    <form aria-label="Filter configuration changes" class="actions" onsubmit={(event) => { event.preventDefault(); setFilters(draft); }}>
      <div class="filter-field">
        <label for="configuration-history-outcome">Outcome</label>
        <select id="configuration-history-outcome" bind:value={draft.outcome}>
          <option value="">All outcomes</option>
          {#each Object.entries(outcomes) as [value, label] (value)}
            <option {value}>{label}</option>
          {/each}
        </select>
      </div>
      <div class="filter-field">
        <label for="configuration-history-from">From (UTC)</label>
        <input id="configuration-history-from" type="date" bind:value={draft.from} />
      </div>
      <div class="filter-field">
        <label for="configuration-history-through">Through (UTC)</label>
        <input id="configuration-history-through" type="date" bind:value={draft.through} />
      </div>
      <div class="filter-field">
        <label for="configuration-history-setting">Setting key</label>
        <input id="configuration-history-setting" type="search" maxlength="128" placeholder="instance.name" bind:value={draft.setting_key} />
      </div>
      <button type="submit" disabled={loading}>Apply filters</button>
      {#if filtered}
        <button type="button" disabled={loading} onclick={() => { draft = {...emptyFilters}; setFilters(draft); }}>Clear filters</button>
      {/if}
    </form>
    {#if error}
      <p role="alert">{error}</p>
    {/if}
    {#if loading}
      <p role="status">Loading change history…</p>
    {:else if entries?.length === 0}
      <p>{filtered ? 'No configuration changes match these filters.' : 'No recorded configuration changes yet.'}</p>
    {/if}
    {#if entries?.length}
      <ol aria-label="Configuration changes">
        {#each entries as entry (entry.id)}
          <li>
            <div class="meta">
              <strong>{outcomes[entry.outcome]}</strong>
              <time datetime={entry.occurred_at}>{dateFormat.format(new Date(entry.occurred_at))} UTC</time>
            </div>
            <div class="meta muted">
              <span title={entry.actor_id}>{entry.actor_username ?? `Account ${entry.actor_id}`}</span>
              <span>{sources[entry.source]}</span>
            </div>
            <ul aria-label="Settings">
              {#each entry.setting_keys as key (key)}
                <li><code>{key}</code></li>
              {/each}
            </ul>
          </li>
        {/each}
      </ol>
    {/if}
    <div class="actions">
      <button type="button" disabled={loading} onclick={() => load()}>Refresh history</button>
      {#if nextBefore}
        <button type="button" disabled={loading} onclick={() => load(nextBefore)}>Load older changes</button>
      {/if}
    </div>
  </div>
</details>

<style>
  details {
    color: var(--color-ink-1);
    border: var(--border-width) solid var(--color-line-1);
    background: var(--color-surface-1);
    border-radius: var(--radius-panel);
    padding: 0.9rem 1rem;
    margin-block-end: 1rem;
  }
  summary {
    font-weight: 650;
    cursor: pointer;
  }
  .history {
    display: grid;
    gap: 0.75rem;
    padding-block-start: 0.75rem;
  }
  p, .muted { color: var(--color-ink-2); }
  p, ol { margin: 0; }
  ol {
    list-style: none;
    padding: 0;
  }
  ol > li {
    padding: 0.75rem 0;
    border-block-start: var(--border-width) solid var(--color-line-1);
  }
  .meta, .actions {
    display: flex;
    flex-wrap: wrap;
    gap: 0.35rem 0.85rem;
    align-items: baseline;
    overflow-wrap: anywhere;
  }
  time { color: var(--color-ink-2); }
  ul {
    display: flex;
    flex-wrap: wrap;
    list-style: none;
    gap: 0.35rem;
    margin: 0.4rem 0 0;
    padding: 0;
  }
  ul li { max-inline-size: 100%; }
  code {
    display: block;
    padding: 0.15rem 0.35rem;
    border: var(--border-width) solid var(--color-line-1);
    border-radius: var(--radius-control);
    overflow-wrap: anywhere;
  }
  form { align-items: end; }
  .filter-field {
    display: grid;
    gap: 0.25rem;
    max-inline-size: 100%;
  }
  button, select, input {
    box-sizing: border-box;
    min-block-size: 2.25rem;
    font: inherit;
    color: var(--color-ink-1);
    background: var(--color-surface-2);
    border: var(--border-width) solid var(--color-line-1);
    border-radius: var(--radius-control);
    padding: 0.35rem 0.65rem;
    cursor: pointer;
  }
  button:disabled {
    opacity: 0.6;
    cursor: default;
  }
</style>
