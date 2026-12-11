<script lang="ts">
  import {
    fetchConfigurationHistory,
    type ConfigurationHistory,
  } from '$lib/api/configuration-history';

  let { revision }: { revision: string } = $props();

  let open = $state(false);
  let entries = $state<ConfigurationHistory['entries']>();
  let nextBefore = $state<string>();
  let loading = $state(false);
  let error = $state('');
  let requestSequence = 0;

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
    timeStyle: 'short',
  });

  async function load(before?: string): Promise<void> {
    const seq = ++requestSequence;
    loading = true;
    error = '';
    try {
      const page = await fetchConfigurationHistory(before);
      if (seq !== requestSequence) return;
      entries = before ? [...(entries ?? []), ...page.entries] : page.entries;
      nextBefore = page.next_before;
    } catch (err) {
      if (seq !== requestSequence) return;
      error = err instanceof Error ? err.message : 'Unable to load configuration history.';
    } finally {
      if (seq === requestSequence) loading = false;
    }
  }

  $effect(() => {
    if (open && revision) void load();
  });
</script>

<details bind:open>
  <summary>Configuration change history</summary>
  <div class="history" aria-busy={loading}>
    <p>Shows validated configuration changes saved or attempted through SourceLab’s administration APIs. Direct TOML and environment edits are not recorded. Setting values are never stored here.</p>
    {#if error}
      <p role="alert">{error}</p>
    {/if}
    {#if loading}
      <p role="status">Loading change history…</p>
    {:else if entries?.length === 0}
      <p>No recorded configuration changes yet.</p>
    {/if}
    {#if entries?.length}
      <ol aria-label="Configuration changes">
        {#each entries as entry (entry.id)}
          <li>
            <div class="meta">
              <strong>{outcomes[entry.outcome]}</strong>
              <time datetime={entry.occurred_at}>{dateFormat.format(new Date(entry.occurred_at))}</time>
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
    border: 1px solid var(--color-line-1);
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
    border-block-start: 1px solid var(--color-line-1);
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
    border: 1px solid var(--color-line-1);
    border-radius: 0.3rem;
    overflow-wrap: anywhere;
  }
  button {
    box-sizing: border-box;
    min-block-size: 2.25rem;
    font: inherit;
    color: var(--color-ink-1);
    background: var(--color-surface-2);
    border: 1px solid var(--color-line-1);
    border-radius: var(--radius-control);
    padding: 0.35rem 0.65rem;
    cursor: pointer;
  }
  button:disabled {
    opacity: 0.6;
    cursor: default;
  }
</style>
