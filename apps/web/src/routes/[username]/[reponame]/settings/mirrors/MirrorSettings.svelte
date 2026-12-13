<script lang="ts">
  import { resolve } from '$app/paths';
  import { tick } from 'svelte';
  import { fetchBranchCatalog, type RepositoryBranch } from '$lib/api/lore';
  import {
    createMirror, listMirrors, removeMirror, scheduleMirror, updateMirror,
    type Mirror, type MirrorDirection, type MirrorListing, type MirrorOptions, type MirrorPeer,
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
  let reviewLocked = $derived(Boolean(listing?.mirrors.find(({ id }) => id === editing)?.review_id));
  let deleting = $state('');
  let formOpen = $state(false);
  let branchSelect = $state<HTMLSelectElement>();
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

  const directionLabels: Record<MirrorDirection, string> = {
    pull: 'Pull to SourceLab', push: 'Push from SourceLab', two_way: 'Two-way sync',
  };
  const statuses: Record<string, string> = {
    pending: 'Waiting for first sync',
    synced: 'In sync',
    replay_baseline_saved: 'In sync · replay starts with the next commit',
    resolution_commit_policy: 'Paused: the resolution pull request could not satisfy the instance’s commit limit. Check its Lore history or ask an instance administrator to adjust the limit.',
    replay_unavailable: 'Paused: experimental replay is disabled or no longer supported for this mapping',
    replay_baseline_required: 'Paused: align the Git and Lore files before replay can start',
    replay_target_diverged: 'Paused: the destination changed; replay will not overwrite it',
    replay_ancestry_unavailable: 'Paused: missing linear ancestry, a merge commit, or more than 64 pending commits',
    replay_no_file_changes: 'Paused: Lore cannot represent a Git commit with no file changes',
    replay_prepare_failed: 'Could not prepare the commit chain; no branch changes were published',
    replay_publish_unconfirmed: 'Could not confirm replay; the next run will verify it before retrying',
    reviewed: 'Reviewed · local differences kept',
    sync_failed: 'Sync failed; will retry',
    network_policy_blocked: 'Sync blocked by destination network policy',
    mirror_setup_failed: 'Could not start the mirror; check destination availability and storage',
    git_dns_failed: 'SourceLab could not resolve the Git host',
    git_tls_failed: 'SourceLab could not verify the Git server’s TLS certificate',
    git_http_rejected: 'The Git server rejected the HTTPS request; check the clone URL and access',
    git_https_failed: 'Git HTTPS request failed; check the clone URL and server connectivity',
    git_tree_unsupported: 'Git tree contains a symlink, submodule, or unsupported file mode',
    local_read_failed: 'Could not read the SourceLab branch',
    local_tip_unavailable: 'SourceLab could not resolve the latest commit on the local branch',
    local_checkout_failed: 'SourceLab could not clone the local branch at the selected commit',
    local_manifest_unsupported_node: 'The Lore branch has an unsupported tree entry, such as a Lore link',
    local_manifest_path_conflict: 'The Lore branch has conflicting or non-portable paths',
    local_empty_directory_conflict: 'An incoming file conflicts with an empty folder on the Lore branch',
    local_manifest_failed: 'SourceLab could not verify the pinned Lore file tree',
    local_snapshot_failed: 'SourceLab cloned the local branch but could not read the files at that commit',
    remote_read_failed: 'Could not read the remote branch',
    local_publish_failed: 'Could not write the snapshot to the SourceLab branch',
    local_publish_candidate_failed: 'Could not prepare a verified Lore commit. No branch update was attempted.',
    local_publish_candidate_pin_failed: 'The temporary Lore checkout did not match the expected branch revision. No branch update was attempted.',
    local_publish_candidate_stage_failed: 'Could not prepare and stage the snapshot in the temporary Lore checkout. No branch update was attempted.',
    local_publish_candidate_commit_failed: 'Lore did not create the expected local mirror commit. No branch update was attempted.',
    local_publish_candidate_verify_failed: 'The prepared Lore commit could not be verified against the source snapshot. No branch update was attempted.',
    local_publish_push_unconfirmed: 'Lore did not confirm the push. Check branch protection and the mirror owner’s write access.',
    local_publish_unverified: 'Could not verify the new Lore revision. Check the branch tip before retrying.',
    remote_publish_failed: 'Could not write the snapshot to the remote branch',
    publication_verification_failed: 'Could not verify the published snapshot',
    lfs_origin_required: 'Git LFS storage origin is not configured on the destination',
    lfs_tracking_removed: 'Git LFS tracking changed; check .gitattributes',
    lfs_object_invalid: 'Git LFS pointer or object could not be verified',
    lfs_transfer_failed: 'Git LFS transfer failed; check peer access and storage',
    awaiting_resolution: 'Paused for conflict review',
    destination_changed: 'Paused: destination changed',
    branch_missing_since_last_sync: 'Paused: a tracked branch is missing',
    source_branch_missing: 'Paused: source branch is missing',
    source_moved: 'Source changed during the run; will recheck',
    tips_changed_during_sync: 'Branch tips moved during the run; will recheck',
    resolved_branch_moved: 'Paused: resolved branch has moved',
    reviewed_peer_moved: 'Paused: reviewed peer has moved',
    review_intent_tips_moved: 'Paused: branches changed before review was created',
    review_disabled: 'Paused: pull requests are disabled',
    peer_unavailable: 'Paused: destination is unavailable',
    queued: 'Queued',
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
    if (mirror.running) return 'Sync running';
    if (!mirror.enabled) return 'Disabled';
    if (listing?.instance_paused) return 'Paused by instance policy';
    return statuses[mirror.status] ?? 'Status unavailable';
  };
  const reason = (cause: unknown, fallback: string) => cause instanceof Error ? cause.message : fallback;

  async function refresh(id: string, guard: AbortController, quiet = false) {
    const version = ++revision;
    try {
      const current = await listMirrors(id, guard.signal);
      if (!guard.signal.aborted && version === revision) {
        listing = current;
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

  function edit(mirror?: Mirror, destination?: MirrorPeer) {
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
    if (!mirror) void tick().then(() => branchSelect?.focus());
  }

  async function perform(run: () => Promise<void>, success: string) {
    if (busy || !scope) return;
    const guard = scope;
    const id = repositoryId;
    busy = true;
    error = '';
    message = '';
    try {
      await run();
      if (guard.signal.aborted) return;
      formOpen = false;
      deleting = '';
      message = success;
      await refresh(id, guard);
    } catch (cause) {
      if (!guard.signal.aborted) error = reason(cause, 'Could not save the mirror change.');
    } finally {
      if (!guard.signal.aborted) busy = false;
    }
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

{#if listing?.can_manage_peers && !archived}
  <MirrorPeerSettings
    {repositoryId}
    peers={listing.peers}
    canAddLorePeer={listing.can_add_lore_peer}
    referenced={listing.mirrors.map(({ peer_ref }) => peer_ref)}
    changed={() => scope ? refresh(repositoryId, scope) : Promise.resolve()}
    canAdd={!listing.instance_paused}
    canMap={Boolean(!listing.instance_paused && !busy && unmappedBranches.length)}
    addMapping={(destination) => edit(undefined, destination)}
  />
{/if}

<SettingsSection id="repository-mirrors" title="Branch mappings">
  <p class="section-intro">Map one remote branch to one local Lore branch per row. Reuse the same Git destination for more branches without entering the URL or credential again. By default, mirrors copy the selected files into one snapshot commit. Pull and two-way mirrors open a SourceLab pull request when incoming changes would overwrite local work.</p>

  {#if loading}
    <p role="status" class="section-intro">Loading mirrors…</p>
  {:else}
    <div class="toolbar">
      <button type="button" class="button" disabled={busy} onclick={() => { if (scope) { void refresh(repositoryId, scope); void readBranches(repositoryId, scope); } }}>Refresh status</button>
      {#if !archived && listing?.available && availablePeers.length && unmappedBranches.length}
        <button type="button" class="button button--primary" disabled={busy} onclick={() => edit()}>Add branch mapping</button>
      {/if}
    </div>
    {#if listing?.instance_paused}
      <p class="section-intro">An instance administrator paused managed mirroring. No new transfers will start. Existing destinations, mappings and queued work are kept; you can still disable or remove them.</p>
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

    {#if listing && !listing.instance_paused && formOpen && !archived}
      <form class="settings-form edit-panel mirror-form" onsubmit={save}>
        <h3>{editing ? 'Edit mirror' : 'Add branch mapping'}</h3>
        {#if !editing}
          <div class="mirror-fields">
            <div class="field">
              <label for="mirror-branch">Local Lore branch</label>
              <select id="mirror-branch" bind:this={branchSelect} bind:value={branch} required disabled={busy}>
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
        <div class="row-actions">
          <button type="button" class="button" disabled={busy} onclick={() => { formOpen = false; }}>Cancel</button>
          <button type="submit" class="button button--primary" disabled={busy}>{editing ? 'Save mirror' : 'Create mapping'}</button>
        </div>
      </form>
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
            <p class="help">Last run: {date(mirror.last_run)} · Next run: {mirror.enabled && !listing.instance_paused ? date(mirror.next_due) : '—'}</p>
            {#if mirror.review_id}
              <a class="text-link review-link" href={resolve('/dashboard/pulls/[id]', { id: mirror.review_id })}>Review sync conflict</a>
            {/if}
            {#if deleting === mirror.id}
              <p class="help">Remove this mirror? Existing branches, commits, and pull requests won’t be deleted.</p>
              <div class="row-actions">
                <button type="button" class="button" disabled={busy} onclick={() => { deleting = ''; }}>Cancel</button>
                <button type="button" class="button button--danger" disabled={busy} onclick={() => perform(() => removeMirror(repositoryId, mirror.id), 'Mirror removed.')}>Confirm removal</button>
              </div>
            {:else}
              <div class="row-actions">
                {#if !archived && !listing.instance_paused && mirror.enabled && remote}
                  <button type="button" class="button" disabled={busy || mirror.running} onclick={() => perform(() => scheduleMirror(repositoryId, mirror.id), 'Sync requested.')}>Sync now</button>
                {/if}
                {#if !archived && !listing.instance_paused}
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
  .mirror-list li { display: grid; gap: var(--space-2); min-width: 0; border: 1px solid var(--color-line-1); border-radius: var(--radius-control); padding: var(--space-4); background: var(--color-surface-2); }
  .mirror-title { margin: 0; }
  h3 { margin: 0; color: var(--color-ink-1); font: 650 var(--type-subheading) var(--font-ui); overflow-wrap: anywhere; }
  h3 span { color: var(--color-ink-3); }
  p.help { margin: 0; overflow-wrap: anywhere; }
  .mirror-status { color: var(--color-ink-2); background: var(--color-surface-3); border-radius: var(--radius-pill); padding: var(--space-1) var(--space-3); font: 550 var(--type-meta) var(--font-ui); }
  .mirror-fields { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--space-4); }
  .mirror-form { gap: var(--space-4); }
  .field label { color: var(--color-ink-2); font: 500 var(--type-body) var(--font-ui); }
  .checks { display: grid; gap: var(--space-2); }
  .review-link { justify-self: start; }
  @media (max-width: 640px) {
    .mirror-fields { grid-template-columns: minmax(0, 1fr); }
    .toolbar { justify-content: flex-start; }
  }
</style>
