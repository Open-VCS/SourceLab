<script lang="ts" generics="Snapshot extends { default: string }">
  import GovernancePolicyForm from '$lib/components/GovernancePolicyForm.svelte';

  let {
    teamId, title, description, label, noun, options, fetchDefault, updateDefault, formatPolicy,
    setting = "default", restriction, unavailable,
  }: {
    teamId: string;
    title: string;
    description: string;
    label: string;
    noun: string;
    setting?: string;
    options: readonly { value: Snapshot['default']; label: string }[];
    fetchDefault: (id: string) => Promise<Snapshot>;
    updateDefault: (id: string, value: Snapshot['default'], restricted?: boolean) => Promise<Snapshot>;
    unavailable?: (snapshot: Snapshot) => string | undefined;
    restriction?: { label: string; enabled: (snapshot: Snapshot) => boolean };
    formatPolicy: (snapshot: Snapshot) => { instance: string; effective: string };
  } = $props();

  let snapshot = $state<Snapshot>();
  let choice = $state<Snapshot['default']>();
  let restricted = $state(false);
  const dirty = $derived(Boolean(snapshot && (choice !== snapshot.default || (restriction && restricted !== restriction.enabled(snapshot)))));
  let error = $state('');
  let loading = $state(true);
  let saving = $state(false);
  let saved = $state(false);
  const id = $props.id();
  let generation = 0;

  async function load(team: string) {
    const epoch = ++generation;
    loading = true;
    saving = false;
    saved = false;
    snapshot = undefined;
    error = '';
    try {
      const view = await fetchDefault(team);
      if (epoch !== generation) return;
      snapshot = view;
      choice = view.default;
      restricted = restriction?.enabled(view) ?? false;
    } catch (cause) {
      if (epoch === generation) error = cause instanceof Error ? cause.message : `Could not load the team ${noun} ${setting}.`;
    } finally {
      if (epoch === generation) loading = false;
    }
  }

  $effect(() => {
    void load(teamId);
    return () => { generation++; };
  });

  async function save() {
    if (!snapshot || choice === undefined || !dirty || saving) return;
    const epoch = generation;
    saving = true;
    error = '';
    saved = false;
    try {
      const restrictionChange = restriction && restricted !== restriction.enabled(snapshot) ? restricted : undefined;
      const view = await updateDefault(teamId, choice, restrictionChange);
      if (epoch !== generation) return;
      snapshot = view;
      choice = view.default;
      restricted = restriction?.enabled(view) ?? false;
      saved = true;
    } catch (cause) {
      if (epoch === generation) error = cause instanceof Error ? cause.message : `Could not save the team ${noun} ${setting}.`;
    } finally {
      if (epoch === generation) saving = false;
    }
  }
</script>

<section aria-labelledby={`${id}-title`}>
  <h2 id={`${id}-title`}>{title}</h2>
  <p>{description}</p>
  {#if loading}<p role="status">Loading team {noun} {setting}…</p>{/if}
  {#if error}<p role="alert">{error}</p>{/if}
  {#if !loading && !snapshot && error}<button type="button" onclick={() => void load(teamId)}>Retry</button>{/if}
  {#if snapshot}
    {@const policy = formatPolicy(snapshot)}
    {@const reason = unavailable?.(snapshot)}
    {#if reason}<p>{reason}</p>{:else}
    <GovernancePolicyForm {saving} onsave={save}>
      <label for={`${id}-choice`}>{label}</label>
      <select id={`${id}-choice`} bind:value={choice} disabled={saving} onchange={() => { saved = false; }}>
        {#each options as option (option.value)}
          <option value={option.value}>{option.label}</option>
        {/each}
      </select>
      {#if restriction}<label><input type="checkbox" bind:checked={restricted} disabled={saving} onchange={() => { saved = false; }} /> {restriction.label}</label>{/if}
      <p>Instance {setting}: {policy.instance}. <strong>Effective team {setting}: {policy.effective}.</strong></p>
      <button type="submit" disabled={saving || !dirty}>Save {noun} {setting}</button>
      {#if saved}<p role="status">Team {noun} {setting} saved.</p>{/if}
      {#if dirty && !saving}<p role="status">Unsaved {noun} {setting}</p>{/if}
    </GovernancePolicyForm>
    {/if}
  {/if}
</section>

<style>
  section { display: grid; gap: var(--space-3); min-width: 0; }
  section { margin-bottom: var(--space-5); }
  h2, p { margin: 0; }
  select, button { width: fit-content; max-width: 100%; padding: var(--space-2) var(--space-3); }
</style>
