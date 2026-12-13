<script lang="ts">
  import { tick } from 'svelte';
  import {
    fetchRepositoryProperties,
    saveRepositoryProperties,
    type RepositoryProperties,
    type RepositoryProperty,
  } from '$lib/api/custom-properties';
  import SettingsSave from '../SettingsSave.svelte';
  import SettingsSection from '../SettingsSection.svelte';
  import { createSettingsSave } from '../settings-session.svelte';

  let { repoId }: { repoId: string } = $props();
  const maxProperties = 20;
  type PropertyKind = 'string' | 'number' | 'boolean';
  type Row = { key: number; name: string; kind: PropertyKind; text: string; flag: boolean };
  let nextKey = 0;
  let rows = $state<Row[]>([]);
  let snapshot = $state.raw<RepositoryProperties>();
  let problem = $state('');
  let reloadNumber = $state(0);
  let addButton = $state<HTMLButtonElement>();

  function apply(state: RepositoryProperties): void {
    snapshot = state;
    rows = state.properties.map(({ name, value }) => ({
      key: nextKey++, name,
      kind: typeof value === 'boolean' ? 'boolean' : typeof value === 'number' ? 'number' : 'string',
      text: typeof value === 'boolean' ? '' : String(value),
      flag: value === true,
    }));
  }

  $effect(() => {
    const id = repoId;
    const requestNumber = reloadNumber;
    const fetcher = new AbortController();
    snapshot = undefined;
    problem = '';
    void fetchRepositoryProperties(id, fetcher.signal).then((result) => {
      if (!fetcher.signal.aborted && requestNumber === reloadNumber) apply(result);
    }).catch((cause: unknown) => {
      if (!fetcher.signal.aborted) problem = cause instanceof Error ? cause.message : 'Could not load custom properties.';
    });
    return () => { fetcher.abort(); };
  });

  function values(): RepositoryProperty[] {
    const names = new Set<string>();
    return rows.map((row) => {
      const name = row.name.trim();
      if (!/^[a-z][a-z0-9_. -]{0,39}$/i.test(name)) {
        throw new Error('Use unique names of 1 to 40 letters, digits, spaces, underscores, periods or hyphens, starting with a letter.');
      }
      if (names.has(name.toLowerCase())) throw new Error(`Duplicate property name: ${name}.`);
      names.add(name.toLowerCase());
      if (row.kind === 'boolean') return { name, value: row.flag };
      if (row.kind === 'number') {
        const value = Number(row.text);
        if (!row.text.trim() || !Number.isFinite(value) || Math.abs(value) > Number.MAX_SAFE_INTEGER) {
          throw new Error(`${name} needs a finite number between −9007199254740991 and 9007199254740991.`);
        }
        return { name, value };
      }
      return { name, value: row.text };
    });
  }

  const createSave = () => createSettingsSave(async () => {
    if (!snapshot) throw new Error('Reload custom properties before saving.');
    apply(await saveRepositoryProperties(repoId, { revision: snapshot.revision, properties: values() }));
  });

  let save = $state.raw(createSave());

  function reload(): void {
    save = createSave();
    reloadNumber++;
  }

  const nameId = (key: number): string => `custom-property-name-${key}`;
  const valueId = (key: number): string => `custom-property-value-${key}`;

  async function addProperty(): Promise<void> {
    if (rows.length < maxProperties && !save.submitting) {
      const key = nextKey++;
      rows.push({ key, name: '', kind: 'string', text: '', flag: false });
      await tick();
      document.getElementById(nameId(key))?.focus();
    }
  }

  async function removeProperty(index: number): Promise<void> {
    const next = rows[index + 1] ?? rows[index - 1];
    rows = rows.filter((_, position) => position !== index);
    await tick();
    if (next) document.getElementById(nameId(next.key))?.focus();
    else addButton?.focus();
  }
</script>

<SettingsSection id="custom-properties" title="Repository-defined properties">
  <p class="section-intro">Properties are visible to everyone who can read this repository. Do not enter credentials or secrets.</p>
  {#if problem}
    <p class="message message--error" role="alert">{problem}</p>
    <button type="button" class="button" onclick={reload}>Retry loading properties</button>
  {:else if !snapshot}
    <p role="status">Loading properties…</p>
  {:else}
    <form class="settings-form" onsubmit={(event) => { event.preventDefault(); void save.submit(); }}>
      {#if rows.length === 0}<p class="section-intro">No custom properties yet.</p>{/if}
      {#each rows as row, index (row.key)}
        <fieldset class="property-row edit-panel" disabled={save.submitting}>
          <legend>Property {index + 1}</legend>
          <label class="field" for={nameId(row.key)}>
            <span>Name</span>
            <input id={nameId(row.key)} type="text" bind:value={row.name} maxlength="40" required />
          </label>
          <label class="field">
            <span>Type</span>
            <select bind:value={row.kind}>
              <option value="string">Text</option><option value="number">Number</option><option value="boolean">Boolean</option>
            </select>
          </label>
          <label class="field" for={valueId(row.key)}>
            <span>Value</span>
            {#if row.kind === 'boolean'}
              <input id={valueId(row.key)} type="checkbox" bind:checked={row.flag} />
            {:else if row.kind === 'number'}
              <input id={valueId(row.key)} type="text" inputmode="decimal" bind:value={row.text} maxlength="32" required />
            {:else}
              <input id={valueId(row.key)} type="text" bind:value={row.text} maxlength="250" />
            {/if}
          </label>
          <button type="button" class="button button--small" aria-label={`Remove property ${index + 1}`} onclick={() => { void removeProperty(index); }}>Remove</button>
        </fieldset>
      {/each}
      <div class="property-actions">
        <button type="button" class="button" bind:this={addButton} disabled={rows.length >= maxProperties || save.submitting} onclick={() => { void addProperty(); }}>Add property</button>
        <span class="help">{rows.length} / {maxProperties} properties</span>
        {#if save.failed}<button type="button" class="button" onclick={reload}>Discard edits and reload</button>{/if}
      </div>
      <SettingsSave {save} label="Save custom properties" disabled={rows.length > maxProperties} />
    </form>
  {/if}
</SettingsSection>

<style>
  .property-row { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)) auto; align-items: end; min-inline-size: 0; gap: var(--space-3); margin: 0; border: var(--border-width) solid var(--color-line-1); }
  legend { padding-inline: var(--space-1); color: var(--color-ink-3); font-size: var(--type-meta); }
  .field input[type='checkbox'] { width: 24px; height: 24px; min-height: 0; align-self: center; }
  .property-actions { display: flex; align-items: center; gap: var(--space-3); flex-wrap: wrap; }
  @media (max-width: 680px) { .property-row { grid-template-columns: 1fr; align-items: stretch; } }
</style>
