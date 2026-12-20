<script lang="ts">
  import { tick, onMount } from 'svelte';
  import { createLabelBot, listLabelBots, revokeLabelBot, type LabelBot, type LabelBotListing, type NewLabelBot } from '$lib/api/label-bots';
  import { listRepositoryLabels, type Label } from '$lib/api/labels';
  import { isRequestAccessDenied } from '$lib/api/request';
  import { dismissOnBackdrop } from '$lib/components/dismiss-on-backdrop';
  import SettingsPanel from '$lib/components/SettingsPanel.svelte';

  let { repoId, repoPath }: { repoId: string; repoPath: string } = $props();
  const scope = new AbortController();
  let listing = $state<LabelBotListing>();
  let labels = $state<Label[]>([]);
  let loading = $state(true);
  let busy = $state(false);
  let name = $state('');
  let labelId = $state('');
  let days = $state<number | undefined>(30);
  let error = $state('');
  let actionError = $state('');
  let notice = $state('');
  let issued = $state<NewLabelBot>();
  let revoking = $state<LabelBot>();
  let dialog = $state<HTMLDialogElement>();
  let opener: HTMLButtonElement | undefined;
  let listHeading = $state<HTMLHeadingElement>();
  let secretField = $state<HTMLInputElement>();
  const botNamePattern = '[a-z0-9][a-z0-9_\\-]{0,47}';

  const expiry = (bot: LabelBot) => new Date(bot.expires_at * 1000).toLocaleDateString();
  const status = (bot: LabelBot) => bot.revoked_at ? 'Revoked' : bot.expires_at * 1000 <= Date.now() ? 'Expired' : 'Issued';
  const message = (cause: unknown, fallback: string) => cause instanceof Error ? cause.message : fallback;
  const labelName = (id: string) => labels.find((label) => label.id === id)?.name ?? 'Label unavailable';

  onMount(() => {
    void load();
    return () => scope.abort();
  });

  async function load() {
    loading = true;
    error = '';
    try {
      const result = await listLabelBots(repoId, scope.signal);
      if (scope.signal.aborted) return;
      listing = result;
      if (result.items.length || result.can_create) {
        labels = await listRepositoryLabels(repoId, scope.signal);
      }
    } catch (cause) {
      if (!scope.signal.aborted) {
        if (isRequestAccessDenied(cause)) {
          issued = undefined;
          listing = undefined;
          labels = [];
        }
        error = message(cause, 'Could not load label bots.');
      }
    } finally {
      if (!scope.signal.aborted) loading = false;
    }
  }

  async function create(event: SubmitEvent) {
    event.preventDefault();
    if (busy || issued || !listing?.can_create || !name || !labelId || days === undefined || !Number.isInteger(days)) return;
    busy = true;
    actionError = '';
    notice = '';
    try {
      const item = await createLabelBot(repoId, name, labelId, days, scope.signal);
      if (scope.signal.aborted) return;
      const { token: _secret, ...row } = item;
      listing.items = [row, ...listing.items].slice(0, 64);
      issued = item;
      name = '';
      labelId = '';
      await tick();
      secretField?.focus();
    } catch (cause) {
      if (!scope.signal.aborted) actionError = message(cause, 'Could not create the label bot.');
    } finally {
      if (!scope.signal.aborted) busy = false;
    }
  }

  async function copyKey() {
    if (!issued) return;
    try {
      await navigator.clipboard.writeText(issued.token);
      notice = 'Label bot key copied.';
    } catch {
      secretField?.focus();
      secretField?.select();
      notice = 'Copy the selected label bot key manually.';
    }
  }

  function confirm(bot: LabelBot, event: MouseEvent) {
    if (!dialog || dialog.open || !(event.currentTarget instanceof HTMLButtonElement)) return;
    opener = event.currentTarget;
    revoking = bot;
    actionError = '';
    notice = '';
    dialog.showModal();
  }

  function closed() {
    revoking = undefined;
    if (opener?.isConnected) opener.focus();
    else listHeading?.focus();
    opener = undefined;
  }

  async function revoke() {
    const bot = revoking;
    if (!bot || !listing || busy) return;
    busy = true;
    actionError = '';
    try {
      await revokeLabelBot(repoId, bot.id, scope.signal);
      if (scope.signal.aborted) return;
      listing.items = listing.items.map((item) => item.id === bot.id ? { ...item, revoked_at: Math.floor(Date.now() / 1000) } : item);
      if (issued?.id === bot.id) issued = undefined;
      notice = 'Label bot revoked.';
      await tick();
      dialog?.close();
    } catch (cause) {
      if (!scope.signal.aborted) actionError = message(cause, 'Could not revoke the label bot.');
    } finally {
      if (!scope.signal.aborted) busy = false;
    }
  }
</script>

<SettingsPanel heading="label-bot-access" title="Issue label access">
  <p>Each bot can add only its selected label. It cannot remove labels, read issues, run CI, sign in, or use Lore.</p>
  <p>Use the issue UUID from the end of its SourceLab URL. The allowed label UUID and request path are shown when you create a bot.</p>
  {#if loading}
    <p role="status">Loading label bots…</p>
  {:else if error}
    <p role="alert" class="message message--error">{error}</p>
    <button class="button start" type="button" onclick={load}>Retry loading label bots</button>
  {:else if listing?.can_create && labels.length}
    <form class="settings-form settings-form--inline" onsubmit={create}>
      <label class="field field--grow"><span>Bot name</span>
        <input bind:value={name} required maxlength="48" pattern={botNamePattern} autocomplete="off" placeholder="triage-bot" />
      </label>
      <label class="field field--grow"><span>Allowed label</span>
        <select bind:value={labelId} required>
          <option value="">Choose a label</option>
          {#each labels as label (label.id)}<option value={label.id}>{label.name}</option>{/each}
        </select>
      </label>
      <label class="field"><span>Expires in days</span>
        <input bind:value={days} required type="number" min="1" max={listing.max_expiry_days} />
      </label>
      <button class="button button--primary" type="submit" disabled={busy || !!issued}>Create label bot</button>
    </form>
  {:else if listing?.read_only}
    <p>This instance is read-only. Label bots cannot be created, used, or revoked while read-only mode is on.</p>
  {:else if listing?.can_create}
    <p>Create a label in <a class="text-link" href={repoPath + '/settings/labels'}>Settings → Labels</a> before creating a bot.</p>
  {:else}
    <p>Label bots require an active, unarchived Lore repository with issues enabled.</p>
  {/if}
  {#if actionError && !revoking}<p role="alert" class="message message--error">{actionError}</p>{/if}
  {#if notice}<p role="status" class="message message--ok">{notice}</p>{/if}
  {#if issued}
    <section class="edit-panel secret" aria-label="New label bot key">
      <p>Save this key in your automation’s secret store. It won’t be shown again.</p>
      <label class="field"><span>Label bot key</span><input readonly value={issued.token} bind:this={secretField} spellcheck={false} autocomplete="off" /></label>
      <p>Send an empty <code>PUT /api/v1/repos/{repoId}/automation/issues/&lt;issue UUID&gt;/labels/{issued.label_id}</code> request with the key in the <code>Authorization: Bearer</code> header.</p>
      <div class="row-actions">
        <button class="button" type="button" onclick={copyKey}>Copy label bot key</button>
        <button class="button" type="button" onclick={() => { issued = undefined; notice = ''; listHeading?.focus(); }}>Hide key</button>
      </div>
    </section>
  {/if}
</SettingsPanel>

{#if listing && !error}
  <SettingsPanel heading="issued-label-bots" title="Issued bots">
    <h3 class="visually-hidden" tabindex="-1" bind:this={listHeading}>Label bot list</h3>
    {#if listing.items.length}
      <ul class="bot-list" aria-label="Label bots">
        {#each listing.items as bot (bot.id)}
          <li class="danger-row">
            <div>
              <strong>{bot.name}</strong> · {status(bot)}
              <p>{labelName(bot.label_id)} · Expires {expiry(bot)}</p>
              <p><code>{bot.label_id}</code></p>
            </div>
            {#if !bot.revoked_at && !listing.read_only}
              <button class="button button--danger" type="button" disabled={busy} onclick={(event) => confirm(bot, event)}>Revoke {bot.name}</button>
            {/if}
          </li>
        {/each}
      </ul>
    {:else}
      <p>No label bots have been issued.</p>
    {/if}
  </SettingsPanel>
{/if}

<dialog bind:this={dialog} use:dismissOnBackdrop onclose={closed} aria-labelledby="revoke-label-bot-title"
  oncancel={(event) => { if (busy) event.preventDefault(); }}>
  <h2 id="revoke-label-bot-title">Revoke {revoking?.name}?</h2>
  <p>Its key will stop working immediately. Labels it already added won’t change.</p>
  {#if actionError}<p role="alert" class="message message--error">{actionError}</p>{/if}
  <div class="row-actions">
    <button class="button" type="button" disabled={busy} onclick={() => dialog?.close()}>Cancel</button>
    <button class="button button--danger" type="button" disabled={busy} onclick={revoke}>Revoke label bot</button>
  </div>
</dialog>

<style>
  .start { justify-self: start; }
  .secret { display: grid; gap: var(--space-3); }
  .bot-list { margin: 0; padding: 0; list-style: none; }
  code { overflow-wrap: anywhere; }
  dialog { box-sizing: border-box; inline-size: min(28rem, calc(100% - 2rem)); padding: var(--space-5); color: var(--color-ink-1); background: var(--color-surface-1); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-panel); }
  dialog::backdrop { background: rgb(0 0 0 / .58); }
  dialog h2, dialog p { margin: 0 0 var(--space-3); overflow-wrap: anywhere; }
</style>
