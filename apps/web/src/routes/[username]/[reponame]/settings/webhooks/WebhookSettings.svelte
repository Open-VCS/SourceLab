<script lang="ts">
  import { addWebhook, listWebhookDeliveries, listWebhooks, pingWebhook, removeWebhook,
    type Webhook, type WebhookDelivery } from '$lib/api/webhooks';

  let { repoId, archived }: { repoId: string; archived: boolean } = $props();
  let hooks = $state<Webhook[]>([]);
  let deliveries = $state<WebhookDelivery[]>([]);
  let ready = $state(false);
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
    hooks = (await listWebhooks(repoId)).items;
    ready = true;
  }

  $effect(() => { void run(load); });

  async function create(event: SubmitEvent) {
    event.preventDefault();
    await run(async () => {
      await addWebhook(repoId, url, secret);
      url = '';
      secret = '';
      await load();
      message = 'Webhook created.';
    });
  }

  async function showDeliveries(id: string) {
    selected = id;
    deliveries = [];
    deliveries = (await listWebhookDeliveries(repoId, id)).items;
  }

  async function testDelivery(id: string) {
    await pingWebhook(repoId, id);
    await showDeliveries(id);
    message = 'Test delivery queued. Refresh to check its result.';
  }

  async function remove(id: string) {
    await removeWebhook(repoId, id);
    if (selected === id) selected = '';
    deleteId = '';
    await load();
    message = 'Webhook removed.';
  }

  function statusText(item: WebhookDelivery) {
    if (item.status_code) return `HTTP ${item.status_code}`;
    if (item.error === 'destination_blocked') return 'Destination blocked by network policy';
    if (item.error === 'key_unavailable') return 'Signing key unavailable';
    if (item.error === 'endpoint_unavailable') return 'Endpoint unavailable';
    if (item.error) return 'Receiver unavailable';
    return '';
  }
</script>

<section aria-label="Repository webhooks">
  <p>Publishing a release queues a <code>release.published</code> event with its pinned Lore revision. Test delivery sends a <code>ping</code>. Pull request updates and native pushes do not send events yet.</p>
  {#if error}<p role="alert">{error}</p>{/if}
  {#if message}<p role="status">{message}</p>{/if}
  {#if !ready}
    {#if busy}<p role="status">Loading webhooks…</p>{:else}<button type="button" onclick={() => run(load)}>Retry</button>{/if}
  {:else}
    {#if archived}
      <p>This repository is archived. Its webhooks do not send new deliveries.</p>
    {:else}
      <form onsubmit={create}>
        <label>Public HTTPS endpoint <input bind:value={url} type="url" required placeholder="https://ci.example.com/sourcelab" /></label>
        <label>Signing secret <input bind:value={secret} type="password" minlength="32" maxlength="256" autocomplete="new-password" required /></label>
        <small>Use the same strong random secret on your receiver. SourceLab will not display it again.</small>
        <button type="submit" disabled={busy}>Add webhook</button>
      </form>
    {/if}
    {#if !hooks.length}<p>No webhooks configured.</p>{/if}
    {#each hooks as hook (hook.id)}
      <article>
        <strong>{hook.url}</strong>
        {#if hook.dropped}<p>{hook.dropped} events could not be queued because delivery capacity was full.</p>{/if}
        <div class="actions">
          <button type="button" disabled={busy} onclick={() => run(() => showDeliveries(hook.id))}>{selected === hook.id ? 'Refresh deliveries' : 'View deliveries'}</button>
          {#if !archived}
            <button type="button" disabled={busy} onclick={() => run(() => testDelivery(hook.id))}>Send test delivery</button>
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
                {#if item.next_attempt_unix > 0 && item.attempts > 0 && item.state === 'queued'}
                  · Next try {new Date(item.next_attempt_unix * 1000).toLocaleString()}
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
  section, form, label, article { display: grid; gap: var(--space-2); min-width: 0; }
  form, article { padding: var(--space-3); border: 1px solid var(--color-line-2); border-radius: var(--radius-panel); overflow-wrap: anywhere; }
  input, button { padding: var(--space-2); border: 1px solid var(--color-line-2); border-radius: var(--radius-control); background: var(--color-surface-2); color: var(--color-ink-1); }
  .actions { display: flex; gap: var(--space-2); flex-wrap: wrap; }
  button { justify-self: start; }
</style>
