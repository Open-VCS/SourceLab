<script lang="ts">
  import { goto } from '$app/navigation';
  import { tick } from 'svelte';
  import { teamHref } from '$lib/team-links';
  import { createTeam } from '$lib/api/teams';
  import { instanceInfo } from '$lib/instance-info.svelte';

  let expanded = $state(false);
  let formInput = $state<HTMLInputElement>();
  let name = $state('');
  let customSlug = $state('');
  let slugEdited = $state(false);
  let saving = $state(false);
  let error = $state('');
  const slug = $derived(slugEdited ? customSlug : name.trim().toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, ''));
  const valid = $derived(name.trim() && /^[a-z0-9]+(?:-[a-z0-9]+)*$/.test(slug));

  async function expand() {
    expanded = !expanded;
    if (expanded) {
      await tick();
      formInput?.focus();
    }
  }

  async function create(event: SubmitEvent) {
    event.preventDefault();
    if (!instanceInfo.canCreateTeam || !valid || saving) return;
    error = '';
    saving = true;
    try {
      const result = await createTeam(name.trim(), slug);
      await goto(teamHref(result.slug, result.id));
      name = '';
      customSlug = '';
      slugEdited = false;
      expanded = false;
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Could not create the team.';
    } finally {
      saving = false;
    }
  }
</script>

<div class="create">
  <button type="button" class="primary" aria-expanded={expanded} aria-controls="new-team" disabled={saving} onclick={() => void expand()}>
    {expanded ? 'Cancel' : 'New team'}
  </button>
  <form id="new-team" hidden={!expanded} onsubmit={create}>
    <h2>Create a team</h2>
    <p>You’ll be its owner. Add members from their existing SourceLab accounts after creating it.</p>
    <label>Team name
      <input bind:this={formInput} bind:value={name} required maxlength="255" disabled={saving} />
    </label>
    <label>Slug
      <input value={slug} oninput={(event) => { slugEdited = true; customSlug = event.currentTarget.value; }}
        required maxlength="255" pattern="[a-z0-9]+(?:-[a-z0-9]+)*" aria-describedby="team-slug-help" disabled={saving} />
    </label>
    <p id="team-slug-help">Use lowercase letters, numbers and single hyphens.</p>
    {#if error}<p role="alert">{error}</p>{/if}
    <button type="submit" class="primary" disabled={!valid || saving}>{saving ? 'Creating…' : 'Create team'}</button>
  </form>
</div>

<style>
  .create { margin-block-end: var(--space-4); min-width: 0; }
  form { margin-block-start: var(--space-3); max-width: 38rem; padding: var(--space-3); background: var(--color-surface-2); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); }
  form:not([hidden]), label { display: grid; gap: var(--space-2); }
  h2, p { margin: 0; }
  h2 { font: 650 var(--type-subheading) var(--font-ui); }
  p { color: var(--color-ink-2); overflow-wrap: anywhere; }
  p[role='alert'] { color: var(--color-status-error); }
  input { min-width: 0; color: var(--color-ink-1); box-sizing: border-box; background: var(--color-surface-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); padding: var(--space-2) var(--space-3); font: var(--type-body) var(--font-ui); }
  button { justify-self: start; padding: var(--space-2) var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); cursor: pointer; }
  button:disabled { opacity: .6; cursor: not-allowed; }
  .primary { color: var(--color-signal-1); background: var(--color-surface-selected); }
</style>
