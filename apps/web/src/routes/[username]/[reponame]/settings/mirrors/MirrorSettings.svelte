<script lang="ts">
  import { resolve } from '$app/paths';
  import { tick } from 'svelte';
  import { dismissOnBackdrop } from '$lib/components/dismiss-on-backdrop';
  import { mirrorStatusLabel } from '$lib/mirror-status';
  import { fetchBranchCatalog, type RepositoryBranch } from '$lib/api/lore';
  import {
    createMirror, listMirrors, removeMirror, scheduleMirror, updateMirror, updateMirrorPolicy,
    type Mirror, type MirrorDirection, type MirrorListing, type MirrorOptions, type MirrorPeer, type MirrorPolicy,
  } from '$lib/api/repository-mirrors';
  import MirrorPeerSettings from './MirrorPeerSettings.svelte';
  import SettingsSection from '../SettingsSection.svelte';

  let { repositoryId, archived }: { repositoryId: string; archived: boolean } = $props();

  let listing = $state.raw<MirrorListing>();
  let availablePeers = $derived(listing?.peers.filter((candidate) => !candidate.unavailable) ?? []);
  let branches = $state.raw<RepositoryBranch[]>([]);
  let error = $state('');
  let branchesLoading = $state(true);
  let branchError = $state('');
  let message = $state('');
  let loading = $state(true);
  let busy = $state(false);
  let editing = $state('');
  let editedMirror = $derived(listing?.mirrors.find(({ id }) => id === editing));
  let reviewLocked = $derived(editedMirror?.review_pending ?? Boolean(editedMirror?.review_id));
  let deleting = $state('');
  let formOpen = $state(false);
  let editor = $state<HTMLDialogElement>();
  let editorError = $state('');
  let refreshButton = $state<HTMLButtonElement>();
  let branch = $state('');
  let peer = $state('');
  let peerBranch = $state('');
  let selectedPeer = $derived(availablePeers.find(({ id }) => id === peer));
  let chooseGitBranch = $derived(selectedPeer?.kind === 'git' && selectedPeer.managed);
  let unmappedBranches = $derived(branches.filter(({ id }) => !listing?.mirrors.some((entry) => entry.local_branch === id)));
  let direction = $state<MirrorDirection>('pull');
  let overwrite = $state(false);
  let replay = $state(false);
  const canReplay = $derived(Boolean(listing?.commit_replay_allowed && selectedPeer?.kind === "git" && direction !== "two_way"));
  let interval = $state<number | undefined>(60);
  let enabled = $state(true);
  let scope: AbortController | undefined;
  let revision = 0;
  let policyDraft = $state<MirrorPolicy>();
  const savedPolicy = $derived(listing?.repository_paused ? 'paused' : 'inherit');
  const selectedPolicy = $derived(policyDraft ?? savedPolicy);
  const policyDirty = $derived(selectedPolicy !== savedPolicy);
  const pausedBy = (current?: MirrorListing) => current?.instance_paused ? 'instance' :
    current?.team_paused ? 'Team' : current?.repository_paused ? 'repository' : undefined;
  const policySource = $derived(pausedBy(listing));
  const policyPaused = $derived(Boolean(policySource));

  const directionLabels: Record<MirrorDirection, string> = {
    pull: 'Pull to SourceLab', push: 'Push from SourceLab', two_way: 'Two-way sync',
  };

  const date = (value: Mirror['last_run']) => {
    if (!value) return '—';
    const parsed = new Date(typeof value === 'number' ? value * 1000 : value);
    if (Number.isNaN(parsed.getTime())) return '—';
    return parsed.toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });
  };
  const branchName = ({ category, name }: RepositoryBranch) => category ? `${category}/${name}` : name;
  const localName = (id: string) => {
    const found = branches.find((entry) => entry.id === id);
    return found ? branchName(found) : id;
  };
  const statusFor = (mirror: Mirror) => {
    if (mirror.running) return mirrorStatusLabel('running');
    if (!mirror.enabled) return mirrorStatusLabel('disabled');
    if (policySource) return `Paused by ${policySource} policy`;
    return mirrorStatusLabel(mirror.status);
  };
  const reason = (cause: unknown, fallback: string) => cause instanceof Error ? cause.message : fallback;

  async function refresh(id: string, guard: AbortController, quiet = false) {
    const version = ++revision;
    try {
      const current = await listMirrors(id, guard.signal);
      if (!guard.signal.aborted && version === revision) {
        listing = current;
        if (pausedBy(current) || (editing && !current.mirrors.some(({ id }) => id === editing))) {
          formOpen = false;
        }
        if (!quiet) error = '';
      }
    } catch (cause) {
      if (!guard.signal.aborted && version === revision && !quiet) error = reason(cause, 'Could not load mirrors.');
    } finally {
      if (!guard.signal.aborted && version === revision && !quiet) loading = false;
    }
  }

  async function readBranches(id: string, guard: AbortController) {
    if (archived) return;
    branchesLoading = true;
    try {
      const result = await fetchBranchCatalog(id);
      if (!guard.signal.aborted) {
        branches = result.branches;
        branchError = '';
      }
    } catch (cause) {
      if (!guard.signal.aborted) branchError = reason(cause, 'Could not load local branches.');
    } finally {
      if (!guard.signal.aborted) branchesLoading = false;
    }
  }

  $effect(() => {
    const id = repositoryId;
    const guard = new AbortController();
    scope = guard;
    policyDraft = undefined;
    void refresh(id, guard);
    void readBranches(id, guard);
    const timer = window.setInterval(() => {
      if (!document.hidden && !busy && listing?.mirrors.some((entry) => entry.enabled)) void refresh(id, guard, true);
    }, 5000);
    return () => {
      guard.abort();
      window.clearInterval(timer);
    };
  });

  async function edit(mirror?: Mirror, destination?: MirrorPeer) {
    if (busy || editor?.open) return;
    editing = mirror?.id ?? '';
    branch = mirror?.local_branch ?? '';
    peer = mirror?.peer_ref ?? destination?.id ?? '';
    peerBranch = mirror?.peer_branch ?? destination?.branch ?? '';
    direction = mirror?.direction ?? 'pull';
    overwrite = mirror?.overwrite ?? false;
    replay = mirror?.replay ?? false;
    interval = mirror?.interval_minutes ?? 60;
    enabled = mirror?.enabled ?? true;
    formOpen = true;
    deleting = '';
    error = '';
    message = '';
    editorError = '';
    await tick();
    editor?.showModal();
  }

  async function perform(run: () => Promise<void>, success: string) {
    if (busy || !scope) return;
    const guard = scope;
    const dialog = editor;
    let failed = false;
    editorError = '';
    const id = repositoryId;
    busy = true;
    error = '';
    message = '';
    try {
      await run();
      if (guard.signal.aborted) return;
      deleting = '';
      message = success;
      await refresh(id, guard);
    } catch (cause) {
      if (guard.signal.aborted) return;
      const failure = reason(cause, 'Could not save the mirror change.');
      if (dialog?.open) editorError = failure;
      else error = failure;
      failed = true;
    } finally {
      if (!guard.signal.aborted) busy = false;
    }
    if (dialog?.open) {
      // Wait for the dialog controls and opener to be enabled again.
      await tick();
      if (guard.signal.aborted || !dialog.isConnected || !dialog.open) return;
      if (failed) {
        const focused = document.activeElement;
        if (focused === dialog || !dialog.contains(focused)) {
          dialog.querySelector<HTMLElement>('select:enabled, input:enabled, button:enabled')?.focus();
        }
        return;
      }
      // Adding the last mapping can remove the opener altogether.
      dialog.close();
      if (document.activeElement === document.body) refreshButton?.focus();
    }
  }

  async function savePolicy(event: SubmitEvent) {
    event.preventDefault();
    if (!listing?.can_change_policy || !policyDirty) return;
    const policy = selectedPolicy;
    await perform(() => updateMirrorPolicy(repositoryId, policy), 'Managed mirroring policy saved.');
    // Keep an unsaved choice when the update or the follow-up GET failed.
    if (savedPolicy === policy) policyDraft = undefined;
  }

  async function save(event: SubmitEvent) {
    event.preventDefault();
    if (!interval || !Number.isInteger(interval)) return;
    const options: MirrorOptions = {
      direction, overwrite: !replay && direction !== 'two_way' && overwrite, replay, interval_minutes: interval, enabled,
    };
    if (editing) {
      const id = editing;
      const changes = reviewLocked ? { interval_minutes: options.interval_minutes, enabled: options.enabled } : options;
      await perform(() => updateMirror(repositoryId, id, changes), 'Mirror settings saved.');
    } else if (branch && peer) {
      const localBranch = branch;
      const peerRef = peer;
      const remoteBranch = peerBranch.trim();
      if (chooseGitBranch && !remoteBranch) return;
      await perform(() => createMirror(repositoryId, {
        ...options, local_branch: localBranch, peer_ref: peerRef,
        ...(chooseGitBranch ? { peer_branch: remoteBranch } : {}),
      }), 'Branch mapping created.');
    }
  }
</script>

{#if error}
  <p class="message message--error" role="alert">{error}</p>
{/if}
{#if message}
  <p class="message message--ok" role="status">{message}</p>
{/if}

{#if listing?.can_change_policy !== undefined}
  <SettingsSection id="mirroring-policy" title="Managed mirroring policy">
    <p class="section-intro">Pause this repository without disabling its individual mappings. Inheriting does not override an instance or Team pause.</p>
    <p id="effective-mirror-policy" class="section-intro">
      <strong>Effective policy: {policySource ? `Paused by ${policySource} policy` : 'No policy pause'}.</strong>
      Instance: {listing.instance_paused ? 'Paused' : 'No pause'}. Team: {listing.team_paused ? 'Paused' : 'No pause'}.
    </p>
    {#if listing.can_change_policy}
      <form class="settings-form" onsubmit={savePolicy}>
        <label class="field">
          <span>Repository mirroring policy</span>
          <select aria-describedby="effective-mirror-policy" value={selectedPolicy} disabled={busy}
            onchange={(event) => { policyDraft = event.currentTarget.value === 'paused' ? 'paused' : 'inherit'; }}>
            <option value="inherit">Inherit parent policy</option>
            <option value="paused">Pause managed mirroring</option>
          </select>
        </label>
        <div class="actions">
          <button type="submit" class="button button--primary" disabled={busy || !policyDirty}>Save mirroring policy</button>
        </div>
        {#if policyDirty && !busy}<p class="section-intro" role="status">Unsaved mirroring policy.</p>{/if}
      </form>
    {:else}
      <p class="section-intro">Saved repository policy: {savedPolicy === 'paused' ? 'Paused' : 'Inherited'}. {archived ? 'Archived repositories cannot change this policy.' : 'This instance is read-only.'}</p>
    {/if}
  </SettingsSection>
{/if}

{#if listing?.can_manage_peers && !archived}
  <MirrorPeerSettings
    {repositoryId}
    peers={listing.peers}
    canAddLorePeer={listing.can_add_lore_peer}
    referenced={listing.mirrors.map(({ peer_ref }) => peer_ref)}
    changed={() => scope ? refresh(repositoryId, scope) : Promise.resolve()}
    canAdd={!policyPaused}
    canMap={Boolean(!policyPaused && !busy && unmappedBranches.length)}
    addMapping={(destination) => edit(undefined, destination)}
  />
{/if}

<SettingsSection id="repository-mirrors" title="Branch mappings">
  <p class="section-intro">Map one remote branch to one local Lore branch per row. Reuse the same Git destination for more branches without entering the URL or credential again. By default, mirrors copy the selected files into one snapshot commit. Pull and two-way mirrors open a SourceLab pull request when incoming changes would overwrite local work.</p>

  {#if loading}
    <p role="status" class="section-intro">Loading mirrors…</p>
  {:else}
    <div class="toolbar">
      <button type="button" class="button" bind:this={refreshButton} disabled={busy} onclick={() => { if (scope) { void refresh(repositoryId, scope); void readBranches(repositoryId, scope); } }}>Refresh status</button>
      {#if !archived && listing?.available && availablePeers.length && unmappedBranches.length}
        <button type="button" class="button button--primary" disabled={busy} onclick={() => edit()}>Add branch mapping</button>
      {/if}
    </div>
    {#if listing?.instance_paused}
      <p class="section-intro">An instance administrator paused managed mirroring. No new transfers will start. Existing destinations, mappings and queued work are kept; you can still disable or remove them.</p>
    {:else if listing?.team_paused}
      <p class="section-intro">The owning Team paused managed mirroring. Existing destinations, mappings and queued work are kept; you can still disable or remove them.</p>
    {:else if listing?.repository_paused}
      <p class="section-intro">Managed mirroring is paused for this repository. Existing destinations, mappings and queued work are kept; you can still disable or remove them.</p>
    {:else if archived}
      <p class="section-intro">This repository is archived. You can view or remove mirror configurations, but cannot create or run mirrors.</p>
    {:else if listing?.can_manage_peers && availablePeers.length === 0}
      <p class="section-intro">{listing.peers.length ? 'Add another destination above or restore trust for an existing destination.' : 'Add a mirror destination above to set up this repository’s first sync.'}</p>
    {:else if listing && !listing.available}
      <p class="section-intro">Mirroring is not enabled on this instance. Ask an instance administrator about enabling it.</p>
    {:else if listing?.peers.length === 0}
      <p class="section-intro">No configured mirror destinations are available for this repository.</p>
    {:else if branchError}
      <p class="message message--error" role="status">{branchError}</p>
    {:else if branchesLoading}
      <p class="section-intro" role="status">Loading local branches…</p>
    {:else if listing && branches.length === 0}
      <p class="section-intro">Publish a commit to a Lore branch before adding a mirror.</p>
    {:else if !unmappedBranches.length}
      <p class="section-intro">All local branches are mapped. A local branch can have one mirror.</p>
    {/if}

    {#if listing && !policyPaused && formOpen && !archived}
      <dialog bind:this={editor} use:dismissOnBackdrop class="settings-dialog overlay-glass"
        aria-labelledby="mirror-editor-title" closedby={busy ? 'none' : 'closerequest'}
        oncancel={(event) => { if (busy) event.preventDefault(); }}
        onclose={() => { if (!editor?.open) formOpen = false; }}>
        <form class="settings-form mirror-form" onsubmit={save}>
          <h2 id="mirror-editor-title">{editing ? 'Edit mirror' : 'Add branch mapping'}</h2>
          {#if !editing}
            <div class="mirror-fields">
              <div class="field">
                <label for="mirror-branch">Local Lore branch</label>
                <select id="mirror-branch" bind:value={branch} required disabled={busy}>
                  <option value="">Select a branch</option>
                  {#each unmappedBranches as candidate (candidate.id)}
                    <option value={candidate.id}>{branchName(candidate)}</option>
                  {/each}
                </select>
              </div>
              <div class="field">
                <label for="mirror-peer">Destination</label>
                <select id="mirror-peer" bind:value={peer} onchange={(event) => { peerBranch = availablePeers.find(({ id }) => id === event.currentTarget.value)?.branch ?? ''; }} required disabled={busy}>
                  <option value="">Select a destination</option>
                  {#each availablePeers as candidate (candidate.id)}
                    <option value={candidate.id}>{candidate.label} ({candidate.kind === 'git' ? 'Git' : 'Lore'}{!candidate.managed || candidate.kind === 'lore' ? ` · ${candidate.branch}` : ''})</option>
                  {/each}
                </select>
              </div>
            </div>
            {#if chooseGitBranch}
              <div class="field">
                <label for="mirror-git-branch">Remote Git branch</label>
                <input id="mirror-git-branch" bind:value={peerBranch} required maxlength="200" placeholder="e.g. Dev or release/1.0" autocomplete="off" spellcheck="false" disabled={busy} />
                <p class="help">Enter the branch name on the Git remote, not a full ref. Names are case-sensitive.</p>
              </div>
            {:else if selectedPeer}
              <p class="help">This destination is pinned to the remote branch <code>{selectedPeer.branch}</code>.</p>
            {/if}
          {:else}
            <p class="help">Local Lore: <code>{localName(branch)}</code> · Remote: <code>{peerBranch}</code></p>
          {/if}
          <div class="mirror-fields">
            <div class="field">
              <label for="mirror-direction">Direction</label>
              <select id="mirror-direction" bind:value={direction} onchange={() => { if (direction === 'two_way') overwrite = false; replay = false; }} disabled={busy || reviewLocked}>
                {#each Object.entries(directionLabels) as [value, label] (value)}
                  <option {value}>{label}</option>
                {/each}
              </select>
            </div>
            <label class="field">
              <span>Sync interval (minutes)</span>
              <input type="number" bind:value={interval} min="1" max="43200" step="1" required disabled={busy} />
            </label>
          </div>
          <div class="checks">
            <label class="check"><input type="checkbox" bind:checked={enabled} disabled={busy} /> Enable scheduled sync</label>
            {#if canReplay || replay}
              <label class="check"><input type="checkbox" bind:checked={replay} onchange={() => { if (replay) overwrite = false; }}
                disabled={busy || reviewLocked || (!canReplay && !replay)} /> Replay commits <span>(Experimental)</span></label>
              <p class="help">Replays individual {direction === "pull" ? "Git changes and titles to Lore" : "Lore changes and titles to Git"} with new commit IDs. This takes longer and uses more network, CPU and temporary disk. Up to 64 pending linear commits; no merges or destination overwrite. {direction === "pull" ? "Start with matching files in Git and Lore. Empty Git commits or changes that cannot be represented in Lore pause replay." : "Start with an empty Git branch or both tips containing the same files."}</p>
              {#if replay && !listing?.commit_replay_allowed}<p class="help">Replay is paused until an administrator enables it in instance Labs.</p>{/if}
            {/if}
            {#if direction !== 'two_way'}
              <label class="check"><input type="checkbox" bind:checked={overwrite} disabled={busy || reviewLocked || replay} /> Overwrite destination changes</label>
              <p class="help">Off by default. When enabled, SourceLab replaces the destination files in a new commit without rewriting history or bypassing branch protection.</p>
              {#if direction === 'pull' && !overwrite}
                <p class="help">If the local branch would be overwritten, open a pull request instead. This mirror never writes back to the remote.</p>
              {/if}
            {:else}
              <p class="help">Neither side is overwritten automatically if both have changed. A contributor must resolve the conflict.</p>
            {/if}
          </div>
          {#if reviewLocked}
            <p class="help">The direction and overwrite setting cannot change until this conflict review is resolved.</p>
          {/if}
          {#if editorError}<p class="message message--error" role="alert">{editorError}</p>{/if}
          <div class="row-actions">
            <button type="button" class="button" disabled={busy} onclick={() => editor?.close()}>Cancel</button>
            <button type="submit" class="button button--primary" disabled={busy}>{busy ? 'Saving…' : editing ? 'Save mirror' : 'Create mapping'}</button>
          </div>
        </form>
      </dialog>
    {/if}

    {#if listing?.mirrors.length}
      <ul class="mirror-list">
        {#each listing.mirrors as mirror (mirror.id)}
          {@const remote = listing.peers.find(({ id }) => id === mirror.peer_ref)}
          <li>
            <div class="mirror-title">
              <h3>
                {#if mirror.direction === 'push'}
                  {localName(mirror.local_branch)} <span>→</span> {mirror.peer_branch}
                {:else}
                  {mirror.peer_branch} <span>{mirror.direction === 'two_way' ? '↔' : '→'}</span> {localName(mirror.local_branch)}
                {/if}
              </h3>
              <span class="mirror-status">{statusFor(mirror)}</span>
            </div>
            <p class="help">{remote?.label ?? mirror.peer_ref} · {directionLabels[mirror.direction]} · Every {mirror.interval_minutes} min{mirror.overwrite ? ' · Overwrite enabled' : ''}{mirror.replay ? ' · Experimental replay' : ''}</p>
            <p class="help">Last run: {date(mirror.last_run)} · Next run: {mirror.enabled && !policyPaused ? date(mirror.next_due) : '—'}</p>
            {#if mirror.status === 'awaiting_resolution'}
              <p class="help">Both branches changed since the last sync. Review the pull request before syncing again.</p>
            {/if}
            {#if mirror.status === 'review_closed'}
              <p class="help">The sync review was closed without merging. The next sync will open a new review if the branches still differ.</p>
            {:else if mirror.direction === 'two_way' && (mirror.status === 'reviewed_peer_moved' || mirror.status === 'resolved_branch_moved')}
              <p class="help">A branch changed after the merge. Sync now checks both tips and opens a new review if both branches exist and their files differ.</p>
            {:else if mirror.direction === 'two_way' && mirror.status === 'review_disabled'}
              <p class="help">Enable pull requests so SourceLab can review the changed branches.</p>
            {:else if mirror.review_id}
              <a class="text-link review-link" href={resolve('/dashboard/pulls/[id]', { id: mirror.review_id })}>Review sync pull request</a>
            {/if}
            {#if deleting === mirror.id}
              <p class="help">Remove this mirror? Existing branches, commits, and pull requests won’t be deleted.</p>
              <div class="row-actions">
                <button type="button" class="button" disabled={busy} onclick={() => { deleting = ''; }}>Cancel</button>
                <button type="button" class="button button--danger" disabled={busy} onclick={() => perform(() => removeMirror(repositoryId, mirror.id), 'Mirror removed.')}>Confirm removal</button>
              </div>
            {:else}
              <div class="row-actions">
                {#if !archived && !policyPaused && mirror.enabled && remote}
                  <button type="button" class="button" disabled={busy || mirror.running} onclick={() => perform(() => scheduleMirror(repositoryId, mirror.id), 'Sync requested.')}>Sync now</button>
                {/if}
                {#if !archived && !policyPaused}
                  <button type="button" class="button" disabled={busy || mirror.running} onclick={() => edit(mirror)}>Edit</button>
                {:else if !archived && mirror.enabled}
                  <button type="button" class="button" disabled={busy || mirror.running} onclick={() => perform(() => updateMirror(repositoryId, mirror.id, { enabled: false }), 'Mirror disabled.')}>Disable schedule</button>
                {/if}
                <button type="button" class="button" disabled={busy || mirror.running} onclick={() => { deleting = mirror.id; formOpen = false; }}>Remove</button>
              </div>
            {/if}
          </li>
        {/each}
      </ul>
    {:else if listing?.peers.length}
      <p class="section-intro">No mirrors configured yet.</p>
    {/if}
  {/if}
</SettingsSection>

<style>
  .toolbar, .mirror-title { display: flex; justify-content: space-between; align-items: flex-start; flex-wrap: wrap; gap: var(--space-3); margin-bottom: var(--space-3); }
  .mirror-list { display: grid; gap: var(--space-3); list-style: none; padding: 0; margin: var(--space-4) 0 0; }
  .mirror-list li { display: grid; gap: var(--space-2); min-width: 0; border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); padding: var(--space-4); background: var(--color-surface-2); }
  .mirror-title { margin: 0; }
  h3 { margin: 0; color: var(--color-ink-1); font: 650 var(--type-subheading) var(--font-ui); overflow-wrap: anywhere; }
  h3 span { color: var(--color-ink-3); }
  p.help { margin: 0; overflow-wrap: anywhere; }
  .mirror-status { color: var(--color-ink-2); background: var(--color-surface-3); border-radius: var(--radius-pill); padding: var(--space-1) var(--space-3); font: 550 var(--type-meta) var(--font-ui); }
  .mirror-fields { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--space-4); }
  .mirror-form { gap: var(--space-4); }
  .mirror-form h2 { margin: 0; font: 600 var(--type-heading) var(--font-ui); }
  .field label { color: var(--color-ink-2); font: 500 var(--type-body) var(--font-ui); }
  .checks { display: grid; gap: var(--space-2); }
  .review-link { justify-self: start; }
  @media (max-width: 640px) {
    .mirror-fields { grid-template-columns: minmax(0, 1fr); }
    .mirror-form :is(.button, .field input, .field select) { min-height: 44px; }
    .toolbar { justify-content: flex-start; }
  }
</style>
