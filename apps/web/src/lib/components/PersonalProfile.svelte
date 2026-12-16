<script lang="ts">
  import { instanceInfo } from '$lib/instance-info.svelte';
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import { tick } from 'svelte';
  import { fetchPersonalProfile, savePersonalProfile, type PersonalProfile, type ProfileContent } from '$lib/api/personal-profile';
  import { authState, initialiseAuth } from '$lib/auth.svelte';
  import MarkdownView from '$lib/components/MarkdownView.svelte';
  import ProfileContributions from '$lib/components/ProfileContributions.svelte';
  import RepositoryAvatar from '$lib/components/RepositoryAvatar.svelte';

  let { username }: { username?: string } = $props();

  initialiseAuth();

  const editorId = $props.id();
  const editorHeadingId = `${editorId}-heading`;

  let profile = $state<PersonalProfile | null>(null);
  let loading = $state(true);
  let error = $state(false);
  let retry = $state(0);
  let edit = $state<ProfileContent>();
  let saving = $state(false);
  let outcome = $state('');
  let saveError = $state('');
  let editorToggle = $state<HTMLButtonElement>();
  let editorHeading = $state<HTMLHeadingElement>();

  const memberSince = $derived(formatMemberSince(profile?.joined));

  function formatMemberSince(value: string | undefined) {
    if (!value) return undefined;
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return undefined;
    return new Intl.DateTimeFormat(undefined, { dateStyle: 'long', timeZone: 'UTC' }).format(date);
  }

  async function startEditing(value: PersonalProfile) {
    const { display_name, bio, readme, published } = value;
    edit = { display_name, bio, readme, published };
    outcome = '';
    await tick();
    editorHeading?.focus();
  }

  function closeEditor(restoreFocus = true) {
    edit = undefined;
    saveError = '';
    if (restoreFocus) editorToggle?.focus();
  }

  async function save(event: SubmitEvent) {
    event.preventDefault();
    if (saving || !edit || !profile) return;
    const current = profile;
    const form = event.currentTarget;
    saving = true;
    saveError = '';
    try {
      const saved = await savePersonalProfile(edit);
      if (profile === current) {
        profile = { ...current, ...saved };
        // The form disappears on success. Restore focus only if it was still inside.
        closeEditor(form instanceof HTMLFormElement && form.contains(document.activeElement));
        outcome = 'Profile saved.';
      }
    } catch (cause) {
      if (profile === current) saveError = cause instanceof Error ? cause.message : 'Could not save the profile.';
    } finally {
      saving = false;
    }
  }

  $effect(() => {
    void retry;
    const name = username;
    if (!name) {
      if (authState.status === 'anonymous') {
        profile = null;
        edit = undefined;
        void goto(`${resolve('/sign-in')}?${new URLSearchParams({ return_to: resolve('/@me') })}`, { replaceState: true });
        return;
      }
      if (authState.status !== 'authenticated') return;
      // Re-evaluate if the account changes in this client session.
      if (!authState.user?.id) return;
    }
    let active = true;
    loading = true;
    profile = null;
    edit = undefined;
    error = false;
    void fetchPersonalProfile(name).then((value) => {
      if (!active) return;
      profile = value;
      if (name && value && name !== value.username) {
        void goto(resolve('/users/[username]/profile', { username: value.username }) + page.url.search + page.url.hash,
          { replaceState: true }).catch(() => undefined);
      }
    }).catch(() => {
      if (active) error = true;
    }).finally(() => {
      if (active) loading = false;
    });
    return () => { active = false; };
  });
</script>

<svelte:head>
  <title>{profile?.display_name || profile?.username || (username ? 'Profile' : 'Your profile')} · SourceLab</title>
  {#if !username || !profile}<meta name="robots" content="noindex" />{/if}
</svelte:head>

<div class="profile">
  {#if loading}
    <p role="status">Loading profile…</p>
  {:else if error}
    <div class="notice">
      <h1>Profile unavailable</h1>
      <p role="alert">Could not load the profile.</p>
      <button class="button" type="button" onclick={() => retry += 1}>Try again</button>
    </div>
  {:else if !profile}
    <div class="notice">
      <h1>Profile not found</h1>
      <p>This profile is not available.</p>
    </div>
  {:else}
    <div class="workspace">
      <header class="identity">
        <span class="initial" aria-hidden="true">{(profile.display_name || profile.username).slice(0, 1).toUpperCase()}</span>
        <div>
          <p class="eyebrow">{username ? 'Profile' : 'Your profile'}</p>
          <h1>{profile.display_name || profile.username}</h1>
          <p class="handle">@{profile.username}</p>
        </div>
        {#if profile.bio}<p class="bio">{profile.bio}</p>{/if}
        {#if memberSince}<p class="muted">Member since <time datetime={profile.joined}>{memberSince}</time></p>{/if}
        {#if !username}
          <div class="identity-actions">
            <span class="badge">{profile.published ? 'Public profile' : 'Private profile'}</span>
            {#if profile.published}
              <a href={resolve('/users/[username]/profile', { username: profile.username })}>View public profile</a>
            {/if}
            <button type="button" class="button" bind:this={editorToggle} aria-expanded={Boolean(edit)}
              aria-controls={edit ? editorId : undefined}
              onclick={() => { if (profile && !edit) void startEditing(profile); else if (!saving) closeEditor(); }}>Edit profile</button>
            <a class="settings" href={resolve('/@me/preferences')}>Account settings</a>
            {#if outcome}<span role="status">{outcome}</span>{/if}
          </div>
        {:else if authState.isAuthenticated && authState.user?.username !== profile.username}
          <div class="identity-actions">
            <a class="settings" href={resolve('/users/[username]/profile/report', { username: profile.username })}>Report profile</a>
          </div>
        {/if}
      </header>

      <div class="overview">
        {#if edit}
          <form id={editorId} class="editor panel" aria-labelledby={editorHeadingId} onsubmit={save}>
            <h2 id={editorHeadingId} bind:this={editorHeading} tabindex="-1">Edit profile</h2>
            <label>Display name <input maxlength="80" bind:value={edit.display_name} /></label>
            <label>Bio <textarea rows="3" maxlength="320" bind:value={edit.bio}></textarea></label>
            <label>Profile README (Markdown) <textarea rows="8" maxlength="16384" bind:value={edit.readme}></textarea></label>
            <label class="visibility"><input type="checkbox" bind:checked={edit.published} /> Make this profile public</label>
            <p class="muted">A public profile shows your username, display name, bio, README and public repositories to people who can browse this instance. Recorded contributions from public repositories are also visible. Your email and private repositories stay hidden.</p>
            {#if saveError}<p role="alert">{saveError}</p>{/if}
            <div class="form-actions">
              <button class="button" type="button" disabled={saving} onclick={() => closeEditor()}>Cancel</button>
              <button class="button primary" type="submit" aria-disabled={saving || undefined}>{saving ? 'Saving…' : 'Save profile'}</button>
            </div>
          </form>
        {/if}
        {#if profile.readme}
          <section class="panel readme" aria-labelledby="profile-readme">
            <h2 id="profile-readme">Profile README</h2>
            <MarkdownView source={profile.readme} />
          </section>
        {/if}
        <section aria-labelledby="owned-repositories">
          <div class="section-heading">
            <h2 id="owned-repositories">{username ? 'Public repositories' : 'Personal repositories'}</h2>
            {#if !username && instanceInfo.canCreateRepository}<a href={resolve('/repositories/new')}>New repository</a>{/if}
          </div>
          {#if profile.repositories.length}
            <ul class="repository-list">
              {#each profile.repositories as repository (repository.id)}
                <li class="panel repository-card">
                  <span class="repository-avatar" aria-hidden="true">
                    <RepositoryAvatar slug={repository.slug} repositoryId={repository.id} version={repository.icon_version} />
                  </span>
                  <div>
                    <a href={resolve('/[username]/[reponame]', { username: profile.username, reponame: repository.slug })}>{repository.slug}</a>
                    {#if repository.description}<p>{repository.description}</p>{/if}
                    <div class="badges">
                      <span class="badge">{repository.visibility}</span>
                      {#if repository.archived}<span class="badge">Archived</span>{/if}
                    </div>
                  </div>
                </li>
              {/each}
            </ul>
          {:else}
            <p class="notice">{username ? 'No public repositories to display.' : 'You don’t own any personal repositories yet.'}</p>
          {/if}
        </section>
        <ProfileContributions username={profile.username} owner={!username} />
      </div>
    </div>
  {/if}
</div>

<style>
  .profile { max-width: 80rem; min-width: 0; min-height: 75vh; margin-inline: auto; padding: clamp(var(--space-4), 3vw, var(--space-10)); }
  .workspace { display: grid; grid-template-columns: minmax(0, 250px) minmax(0, 1fr); align-items: start; gap: clamp(var(--space-4), 4vw, var(--space-10)); }
  .identity, .overview { display: grid; gap: var(--space-3); min-width: 0; overflow-wrap: anywhere; }
  .overview { gap: var(--space-5); }
  .initial, .repository-avatar { display: grid; place-items: center; background: var(--color-surface-selected); color: var(--color-signal-1); font-weight: 700; }
  .initial { width: min(100%, 176px); aspect-ratio: 1; border: var(--border-width) solid var(--color-line-2); border-radius: 50%; font-size: clamp(24px, 6vw, 68px); }
  h1 { margin: 0; color: var(--color-ink-1); font: 700 var(--type-title) var(--font-ui); letter-spacing: -.025em; overflow-wrap: anywhere; }
  .eyebrow, .handle, .muted, .bio { margin: 0; }
  .eyebrow, .handle, .muted { color: var(--color-ink-2); font: var(--type-meta) var(--font-ui); }
  .eyebrow { font-weight: 650; }
  .bio, .repository-card p { white-space: pre-line; overflow-wrap: anywhere; }
  .identity-actions { display: flex; flex-flow: column wrap; align-items: start; gap: var(--space-2); }
  .button { display: inline-flex; align-items: center; justify-content: center; min-height: 40px; padding: var(--space-2) var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-2); color: var(--color-ink-1); font: 650 var(--type-meta) var(--font-ui); cursor: pointer; }
  .button:not(:disabled, [aria-disabled='true']):hover { background: var(--color-surface-3); }
  .button:is(:disabled, [aria-disabled='true']) { cursor: not-allowed; opacity: .65; }
  .primary { color: var(--color-signal-1); background: var(--color-surface-selected); border-color: var(--color-signal-1); }
  .profile :is(a, button, input, textarea):focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: 2px; }
  .section-heading, .form-actions { display: flex; flex-wrap: wrap; align-items: baseline; justify-content: space-between; gap: var(--space-2); margin-block-end: var(--space-3); }
  .form-actions { justify-content: flex-end; margin: 0; }
  h2 { margin: 0; font: 650 var(--type-subheading) var(--font-ui); }
  .profile a { color: var(--color-signal-1); font-weight: 650; overflow-wrap: anywhere; }
  .profile a:hover { text-decoration: underline; }
  .panel, .notice { border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-1); }
  .repository-list { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 270px), 1fr)); gap: var(--space-3); padding: 0; margin: 0; list-style: none; }
  .repository-card { display: grid; grid-template-columns: auto minmax(0, 1fr); align-items: start; gap: var(--space-3); min-width: 0; padding: var(--space-4); }
  .repository-avatar { width: 32px; aspect-ratio: 1; border-radius: var(--radius-control); font-size: 11px; }
  .repository-card p { margin: var(--space-1) 0 0; color: var(--color-ink-2); }
  .badges { display: flex; flex-wrap: wrap; gap: var(--space-1); margin-block-start: var(--space-2); }
  .badge { color: var(--color-ink-2); padding: 2px var(--space-2); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-pill); font: var(--type-caption) var(--font-ui); text-transform: capitalize; }
  .notice, .editor { min-width: 0; margin: 0; padding: var(--space-4); }
  .readme h2 { padding: var(--space-3) var(--space-4); border-bottom: var(--border-width) solid var(--color-line-1); }
  .editor { display: grid; gap: var(--space-3); }
  .editor label { display: grid; gap: var(--space-1); font: 650 var(--type-meta) var(--font-ui); }
  .editor :is(input:not([type="checkbox"]), textarea) { width: 100%; min-width: 0; padding: var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-2); color: var(--color-ink-1); font: var(--type-body) var(--font-ui); }
  .editor textarea { resize: vertical; }
  .editor .visibility { display: flex; align-items: center; gap: var(--space-2); min-height: 32px; }
  @media (max-width: 690px) {
    .workspace { grid-template-columns: minmax(0, 1fr); }
    .identity { grid-template-columns: auto minmax(0, 1fr); align-items: center; }
    .initial { width: 60px; }
    .identity > :nth-child(n+3) { grid-column: 1 / -1; }
    .identity h1 { font: 700 var(--type-heading) var(--font-ui); }
    .identity-actions { flex-flow: row wrap; align-items: center; }
    .button { min-height: 44px; }
  }
</style>
