<script lang="ts">
  import { addWebhook, listWebhookDeliveries, listWebhooks, pingWebhook, removeWebhook, retryWebhookDelivery,
    updateWebhookEvents, type Webhook, type WebhookDelivery, type WebhookPauseReason, type WebhookScope } from '$lib/api/webhooks';

  let { webhookScope, archived = false }: { webhookScope: WebhookScope; archived?: boolean } = $props();
  import WebhookEventPicker from './WebhookEventPicker.svelte';

  const label = {
    repository: 'Repository webhooks',
    team: 'Team webhooks',
    system: 'System hooks',
  };
  let hooks = $state<Webhook[]>([]);
  let deliveries = $state<WebhookDelivery[]>([]);
  let allowedEvents = $state<string[]>([]);
  let events = $state(['release.published']);
  let editingId = $state('');
  let editedEvents = $state<string[]>([]);
  let ready = $state(false);
  let pauseReason = $state<WebhookPauseReason>('');
  const mayWrite = $derived(!archived && pauseReason !== 'instance_read_only');
  let selected = $state('');
  let deleteId = $state('');
  let url = $state('');
  let secret = $state('');
  let busy = $state(false);
  let error = $state('');
  let message = $state('');

  async function run(task: () => Promise<void>) {
    busy = true;
    error = '';
    message = '';
    try { await task(); }
    catch (cause) { error = cause instanceof Error ? cause.message : 'Could not update webhooks.'; }
    finally { busy = false; }
  }

  async function load() {
    const result = await listWebhooks(webhookScope);
    hooks = result.items;
    pauseReason = result.delivery_pause_reason;
    allowedEvents = result.events;
    ready = true;
  }

  $effect(() => { void run(load); });

  async function create(event: SubmitEvent) {
    event.preventDefault();
    await run(async () => {
      await addWebhook(webhookScope, url, secret, events);
      events = ['release.published'];
      url = '';
      secret = '';
      await load();
      message = 'Webhook created.';
    });
  }

  async function saveSubscriptions(id: string) {
    const result = await updateWebhookEvents(webhookScope, id, editedEvents);
    hooks = hooks.map((hook) => hook.id === id ? result : hook);
    editingId = '';
    message = 'Webhook events saved.';
  }

  async function showDeliveries(id: string) {
    selected = id;
    deliveries = [];
    await refreshDeliveries(id);
  }

  async function refreshDeliveries(id: string) {
    const result = await listWebhookDeliveries(webhookScope, id);
    deliveries = result.items;
    pauseReason = result.delivery_pause_reason;
  }

  async function testDelivery(id: string) {
    await pingWebhook(webhookScope, id);
    await showDeliveries(id);
    message = 'Test delivery queued. Refresh to check its result.';
  }

  async function retryDelivery(hook: string, id: string) {
    await retryWebhookDelivery(webhookScope, hook, id);
    // Keep the history in view and disable the action immediately, even
    // when reloading it fails after the server has accepted the retry.
    deliveries = deliveries.map((item) => item.id === id ? { ...item, state: 'queued', can_retry: false } : item);
    message = 'Retry queued for the original delivery.';
    await refreshDeliveries(hook);
  }

  async function remove(id: string) {
    await removeWebhook(webhookScope, id);
    if (selected === id) selected = '';
    deleteId = '';
    await load();
    message = 'Webhook removed.';
  }

  function statusText(item: WebhookDelivery) {
    if (item.error === 'subscription_unavailable') return 'Event subscription no longer permits delivery';
    if (item.error === 'attempts_exhausted') return 'Delivery attempts exhausted';
    if (item.status_code) return `HTTP ${item.status_code}`;
    if (item.error === 'destination_blocked') return 'Destination blocked by network policy';
    if (item.error === 'key_unavailable') return 'Signing key unavailable';
    if (item.error === 'endpoint_unavailable') return 'Endpoint unavailable';
    if (item.error) return 'Receiver unavailable';
    return '';
  }
</script>

<section aria-label={label[webhookScope.kind]}>
  {#if webhookScope.kind === 'repository'}
    <p>Choose which SourceLab events each endpoint receives. Pull request events include the exact Lore source and target revisions. Direct native pushes do not send these events. Test delivery queues a <code>ping</code>.</p>
  {:else if webhookScope.kind === 'system'}
    <p>Receive signed <code>release.published</code> events for active public repositories across the instance. Private repositories are not included. Test delivery queues a <code>ping</code> without any repository data.</p>
    <p>Use a receiver you trust. A system hook may send the repository slug and release version, IDs, and pinned revision outside your instance.</p>
  {:else}
    <p>Receive signed <code>release.published</code> events for active repositories in this team, including private repositories. Use a receiver you trust with release and repository metadata.</p>
  {/if}
  {#if error}<p role="alert">{error}</p>{/if}
  {#if message}<p role="status">{message}</p>{/if}
  {#if !ready}
    {#if busy}<p role="status">Loading webhooks…</p>{:else}<button type="button" onclick={() => run(load)}>Retry</button>{/if}
  {:else}
    {#if pauseReason === 'instance_read_only'}
      <p role="status">This instance is read-only. Webhook changes and outbound delivery are paused. You can still view delivery history.</p>
    {:else if pauseReason === 'instance_policy'}
      <p role="status">Outbound webhook delivery is paused by instance policy. Queued deliveries wait until the pause ends; requests already in flight may finish.</p>
    {/if}
    {#if archived}
      <p>This repository is archived. Its webhooks do not send new deliveries.</p>
    {:else if mayWrite}
      <form onsubmit={create}>
        <label>Public HTTPS endpoint <input bind:value={url} type="url" required placeholder="https://ci.example.com/sourcelab" /></label>
        <label>Signing secret <input bind:value={secret} type="password" minlength="32" maxlength="256" autocomplete="new-password" required /></label>
        <small>Use the same strong random secret on your receiver. SourceLab will not display it again.</small>
        {#if webhookScope.kind === 'repository'}<WebhookEventPicker options={allowedEvents} bind:selected={events} disabled={busy} />{/if}
        <button type="submit" disabled={busy || !events.length}>Add webhook</button>
      </form>
    {/if}
    {#if !hooks.length}<p>No webhooks configured.</p>{/if}
    {#each hooks as hook (hook.id)}
      <article>
        <strong>{hook.url}</strong>
        <p class="subscriptions">Events: <code>{hook.events.join(', ')}</code></p>
        {#if mayWrite && editingId === hook.id}
          <WebhookEventPicker options={allowedEvents} bind:selected={editedEvents} disabled={busy} />
          <div class="actions">
            <button type="button" disabled={busy || !editedEvents.length} onclick={() => run(() => saveSubscriptions(hook.id))}>Save events</button>
            <button type="button" disabled={busy} onclick={() => { editingId = ''; }}>Cancel editing events</button>
          </div>
        {/if}
        {#if hook.paused}<p>Paused because the owner who configured this webhook no longer has access. {#if mayWrite}Remove it and add a new endpoint to resume.{/if}</p>{/if}
        {#if hook.dropped}<p>{hook.dropped} events could not be queued because delivery capacity was full.</p>{/if}
        <div class="actions">
          <button type="button" disabled={busy} onclick={() => run(() => showDeliveries(hook.id))}>{selected === hook.id ? 'Refresh deliveries' : 'View deliveries'}</button>
          {#if mayWrite}
            {#if webhookScope.kind === 'repository' && editingId !== hook.id}
              <button type="button" disabled={busy} onclick={() => { editingId = hook.id; editedEvents = [...hook.events]; }}>Edit events</button>
            {/if}
            {#if !hook.paused}<button type="button" disabled={busy} onclick={() => run(() => testDelivery(hook.id))}>Send test delivery</button>{/if}
            {#if deleteId === hook.id}
              <button type="button" disabled={busy} onclick={() => run(() => remove(hook.id))}>Confirm remove webhook</button>
              <button type="button" disabled={busy} onclick={() => { deleteId = ''; }}>Cancel</button>
            {:else}
              <button type="button" disabled={busy} onclick={() => { deleteId = hook.id; }}>Remove webhook</button>
            {/if}
          {/if}
        </div>
        {#if selected === hook.id}
          {#if !deliveries.length}<p>No recent deliveries.</p>{/if}
          <ul aria-label="Recent webhook deliveries">
            {#each deliveries as item (item.id)}
              <li><strong>{item.event}</strong> · {item.state} · {item.attempts} attempts
                {#if statusText(item)} · {statusText(item)}{/if}
                {#if !pauseReason && item.next_attempt_unix > 0 && item.attempts > 0 && item.state === 'queued'}
                  · Next try {new Date(item.next_attempt_unix * 1000).toLocaleString()}
                {/if}
                {#if mayWrite && item.can_retry}
                  <button type="button" disabled={busy} onclick={() => run(() => retryDelivery(hook.id, item.id))}>Retry delivery</button>
                {/if}
              </li>
            {/each}
          </ul>
        {/if}
      </article>
    {/each}
  {/if}
</section>

<style>
  .subscriptions { overflow-wrap: anywhere; }
  section, form, label, article { display: grid; gap: var(--space-2); min-width: 0; }
  form, article { padding: var(--space-3); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-panel); overflow-wrap: anywhere; }
  input, button { padding: var(--space-2); border: var(--border-width) solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-2); color: var(--color-ink-1); }
  .actions { display: flex; gap: var(--space-2); flex-wrap: wrap; }
  button { justify-self: start; }
</style>
