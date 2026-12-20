<script lang="ts">
  import { onDestroy } from 'svelte';
  import {
    createMirrorPeer, removeMirrorPeer, type MirrorPeer, type MirrorPeerKind,
  } from '$lib/api/repository-mirrors';
  import SettingsSection from '../SettingsSection.svelte';

  let { repositoryId, peers, referenced, canAddLorePeer, canAdd, changed, canMap, addMapping }: {
    repositoryId: string;
    peers: MirrorPeer[];
    referenced: string[];
    canAddLorePeer: boolean;
    canAdd: boolean;
    changed: () => Promise<void>;
    canMap: boolean;
    addMapping: (peer: MirrorPeer) => void;
  } = $props();

  let formOpen = $state(false);
  let kind = $state<MirrorPeerKind>('git');
  let label = $state('');
  let url = $state('');
  let branch = $state('');
  let nativeId = $state('');
  let username = $state('');
  let secret = $state('');
  let advanced = $state(false);
  let lfsOrigins = $state('');
  let busy = $state(false);
  let confirming = $state('');
  let error = $state('');
  let notice = $state('');
  let alive = true;
  onDestroy(() => { alive = false; });

  const nativeIdentifier = (value: string) => /^[a-f0-9]{32}$/.test(value) && !/^0+$/.test(value);
  const origins = $derived(lfsOrigins.split(/\r?\n/).map((value) => value.trim()).filter(Boolean));
  const validUrl = (value: string, scheme: string, originOnly = false) => {
    try {
      const parsed = new URL(value);
      return parsed.protocol === scheme && Boolean(parsed.hostname) &&
        !parsed.username && !parsed.password && !parsed.search && !parsed.hash &&
        (originOnly ? parsed.pathname === '/' : parsed.pathname !== '/');
    } catch {
      return false;
    }
  };
  function validLoreUrl(value: string) {
    try {
      const parsed = new URL(value);
      return parsed.protocol === 'lores:' && Boolean(parsed.port) && Boolean(parsed.hostname) &&
        !parsed.username && !parsed.password && !parsed.search && !parsed.hash &&
        (!parsed.pathname || parsed.pathname === '/' || parsed.pathname === `/${nativeId.trim().toLowerCase()}`);
    } catch {
      return false;
    }
  }

  const canSave = $derived(Boolean(label.trim() && (
    kind === 'lore'
      ? canAddLorePeer && validLoreUrl(url.trim()) && nativeIdentifier(nativeId.trim().toLowerCase()) && nativeIdentifier(branch.trim().toLowerCase()) && secret
      : validUrl(url.trim(), 'https:') && Boolean(username.trim()) === Boolean(secret) &&
        origins.every((origin) => validUrl(origin, 'https:', true))
  )));

  function clearForm() {
    kind = 'git';
    label = '';
    url = '';
    branch = '';
    nativeId = '';
    username = '';
    secret = '';
    lfsOrigins = '';
    advanced = false;
  }

  function changeKind() {
    url = '';
    branch = '';
    nativeId = '';
    username = '';
    secret = '';
    lfsOrigins = '';
    advanced = false;
    error = '';
  }

  async function save(event: SubmitEvent) {
    event.preventDefault();
    if (!canSave || busy) return;
    busy = true;
    notice = '';
    error = '';
    try {
      const saved = await createMirrorPeer(repositoryId, {
        label: label.trim(),
        kind,
        url: url.trim(),
        branch: kind === 'lore' ? branch.trim().toLowerCase() : '',
        ...(kind === 'lore' ? { native_id: nativeId.trim().toLowerCase() } : {}),
        ...(kind === 'git' && username.trim() ? { username: username.trim() } : {}),
        ...(secret ? { secret } : {}),
        ...(kind === 'git' && origins.length ? { lfs_allowed_origins: origins } : {}),
      });
      if (!alive) return;
      clearForm();
      formOpen = false;
      notice = `${saved.label} added. Add a branch mapping to start syncing.`;
      await changed();
    } catch (cause) {
      if (alive) error = cause instanceof Error ? cause.message : 'Could not add the mirror destination.';
    } finally {
      if (alive) busy = false;
    }
  }

  async function remove(peer: MirrorPeer) {
    if (busy || referenced.includes(peer.id)) return;
    busy = true;
    notice = '';
    error = '';
    try {
      await removeMirrorPeer(repositoryId, peer.id);
      if (!alive) return;
      confirming = '';
      notice = `${peer.label} removed from mirror destinations.`;
      await changed();
    } catch (cause) {
      if (alive) error = cause instanceof Error ? cause.message : 'Could not remove the mirror destination.';
    } finally {
      if (alive) busy = false;
    }
  }
</script>

<SettingsSection id="mirror-destinations" title="Mirror destinations">
  <p class="section-intro">Add a destination for this repository using its clone URL and a scoped credential. SourceLab won’t display the credential after saving.</p>
  {#if error}<p role="alert" class="message message--error">{error}</p>{/if}
  {#if notice}<p role="status" class="message message--ok">{notice}</p>{/if}
  {#if canAdd && formOpen}
    <form class="settings-form edit-panel peer-form" onsubmit={save}>
      <h3>Add a mirror destination</h3>
      <div class="peer-fields">
        <div class="field">
          <label for="mirror-peer-kind">Repository type</label>
          <select id="mirror-peer-kind" bind:value={kind} onchange={changeKind} disabled={busy}>
            <option value="git">Git</option>
            <option value="lore" disabled={!canAddLorePeer}>Lore</option>
          </select>
          {#if !canAddLorePeer}<p class="help">Lore destinations require a trusted instance under Server settings → Mirroring. No separate approval is needed for public Git HTTPS destinations.</p>{/if}
        </div>
        <div class="field">
          <label for="mirror-peer-label">Destination name</label>
          <input id="mirror-peer-label" bind:value={label} required maxlength="120" placeholder="e.g. Off-site mirror" disabled={busy} />
        </div>
      </div>
      <div class="field">
        <label for="mirror-peer-url">Repository URL</label>
        <input id="mirror-peer-url" type="url" bind:value={url} required maxlength="2048" placeholder={kind === 'git' ? 'https://git.example.net/team/project.git' : 'lores://lore.example.net:41337'} autocomplete="off" disabled={busy} />
        <p class="help">{kind === 'git' ? 'Use an HTTPS clone URL without credentials. Private origins must be listed under Server settings → Mirroring.' : 'Use the secure lores:// clone URL. The server certificate must be trusted by this instance.'}</p>
      </div>
      <div class="peer-fields">
        {#if kind === 'lore'}
          <div class="field">
            <label for="mirror-peer-branch">Remote Lore branch ID</label>
            <input id="mirror-peer-branch" bind:value={branch} required maxlength="32" placeholder="32-character hexadecimal ID" autocomplete="off" spellcheck="false" disabled={busy} />
          </div>
          <div class="field">
            <label for="mirror-peer-native-id">Remote Lore repository ID</label>
            <input id="mirror-peer-native-id" bind:value={nativeId} required maxlength="32" placeholder="32-character hexadecimal ID" autocomplete="off" spellcheck="false" disabled={busy} />
          </div>
        {:else}
          <div class="field">
            <label for="mirror-peer-username">Git username</label>
            <input id="mirror-peer-username" bind:value={username} maxlength="1024" autocomplete="off" disabled={busy} />
          </div>
        {/if}
      </div>
      {#if kind === 'lore'}
        <p class="help">Copy the immutable IDs from the remote repository. In a Lore clone, <code>lore --remote repository info</code> shows the repository ID, and <code>lore --remote branch info main</code> shows the branch ID for <code>main</code>.</p>
      {/if}
      <div class="field">
        <label for="mirror-peer-secret">{kind === 'git' ? 'Git access token or password' : 'Lore access token'}</label>
        <input id="mirror-peer-secret" type="password" bind:value={secret} required={kind === 'lore' || Boolean(username.trim())} maxlength="8192" autocomplete="new-password" disabled={busy} />
        <p class="help">{kind === 'git' ? 'Leave username and credential blank for a public read-only Git remote. For private repos or push, enter both.' : 'Use a read-only token for pull, or a Mirror write token for push and two-way sync.'}</p>
      </div>
      {#if kind === 'git'}
        <details bind:open={advanced}>
          <summary>Advanced: Git LFS storage</summary>
          <div class="field lfs">
            <label for="mirror-lfs-origins">Additional Git LFS HTTPS origins</label>
            <textarea id="mirror-lfs-origins" bind:value={lfsOrigins} rows="3" placeholder="https://storage.example.net" disabled={busy}></textarea>
            <p class="help">One origin per line, with no path. Only add a trusted host used by this destination for Git LFS objects.</p>
          </div>
        </details>
      {/if}
      <div class="row-actions">
        <button type="button" class="button" disabled={busy} onclick={() => { clearForm(); formOpen = false; error = ''; }}>Cancel</button>
        <button type="submit" class="button button--primary" disabled={busy || !canSave}>Save destination</button>
      </div>
    </form>
  {:else if canAdd}
    <button type="button" class="button button--primary" disabled={busy} onclick={() => { formOpen = true; error = ''; notice = ''; confirming = ''; }}>Add mirror destination</button>
  {/if}
  {#if peers.length > 0}
    <ul class="destinations">
      {#each peers as peer (peer.id)}
        <li>
          <div>
            <strong>{peer.label}</strong>
            <p class="help">{peer.kind === 'git' ? 'Git' : 'Lore'}{peer.branch && (!peer.managed || peer.kind === 'lore') ? ` · ${peer.branch}` : ''}{peer.managed ? '' : ' · Instance configuration'}{peer.unavailable ? ' · Unavailable' : ''}</p>
          </div>
          <div class="row-actions">
            {#if canMap && !peer.unavailable}
              <button type="button" class="button" disabled={busy} onclick={() => addMapping(peer)}>Map branch<span class="sr-only"> on {peer.label}</span></button>
            {/if}
          {#if peer.managed}
            {#if referenced.includes(peer.id)}
              <p class="help">In use by a mirror</p>
            {:else if confirming === peer.id}
              <div class="row-actions">
                <button type="button" class="button" disabled={busy} onclick={() => { confirming = ''; }}>Cancel removal</button>
                <button type="button" class="button button--danger" disabled={busy} onclick={() => remove(peer)}>Confirm destination removal</button>
              </div>
            {:else}
              <button type="button" class="button" disabled={busy} onclick={() => { confirming = peer.id; formOpen = false; clearForm(); notice = ''; error = ''; }}>Remove destination</button>
            {/if}
          {/if}
          </div>
        </li>
      {/each}
    </ul>
  {/if}
</SettingsSection>

<style>
  .peer-form { gap: var(--space-4); }
  .peer-fields { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--space-4); }
  h3, strong { margin: 0; color: var(--color-ink-1); font: 650 var(--type-subheading) var(--font-ui); overflow-wrap: anywhere; }
  p.help { margin: 0; overflow-wrap: anywhere; }
  .field label, summary { color: var(--color-ink-2); font: 500 var(--type-body) var(--font-ui); }
  summary { cursor: pointer; }
  .lfs { margin-top: var(--space-3); }
  .message { margin-bottom: var(--space-3); }
  .destinations { display: grid; gap: var(--space-3); list-style: none; padding: 0; margin: var(--space-4) 0 0; }
  .destinations li { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: var(--space-3); min-width: 0; border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); padding: var(--space-3); background: var(--color-surface-2); }
  @media (max-width: 640px) { .peer-fields { grid-template-columns: minmax(0, 1fr); } }
</style>
