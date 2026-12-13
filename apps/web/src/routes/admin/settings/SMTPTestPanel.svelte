<script lang="ts">
  import { sendSMTPTest } from '$lib/api/instance-smtp';

  const { configured, email }: { configured: boolean; email: string } = $props();
  let confirmationFor = $state('');
  let sending = $state(false);
  let notice = $state('');
  let error = $state('');

  async function verifyDelivery() {
    if (!configured || !email || confirmationFor !== email || sending) return;
    const recipient = confirmationFor;
    confirmationFor = '';
    sending = true;
    notice = '';
    error = '';
    try {
      await sendSMTPTest(recipient);
      if (email === recipient) notice = 'The SMTP relay accepted the test message. Check your inbox and spam folder.';
    } catch (cause) {
      if (email === recipient) error = cause instanceof Error ? cause.message : 'SourceLab could not send the test message.';
    } finally {
      sending = false;
    }
  }
</script>

<section class="smtp-test" aria-labelledby="email-delivery-heading">
  <h3 id="email-delivery-heading">Test email delivery</h3>
  {#if !configured}
    <p>Set the relay address and sender in sourcelab.toml or the deployment environment to send a test message. Setting up the relay does not enable automatic emails.</p>
  {:else if !email}
    <p>Your administrator account needs an email address to receive the test.</p>
  {:else}
    <p>Send one test message to your own account. This does not verify your address or turn on notifications.</p>
    {#if confirmationFor === email}
      <p>Send the test message to <strong>{email}</strong>?</p>
      <div class="actions">
        <button type="button" onclick={() => { confirmationFor = ''; }}>Cancel</button>
        <button class="primary" type="button" onclick={() => void verifyDelivery()}>Confirm and send</button>
      </div>
    {:else}
      <button type="button" disabled={sending} onclick={() => { confirmationFor = email; notice = ''; error = ''; }}>
        {sending ? 'Sending…' : 'Send test email'}
      </button>
    {/if}
    {#if notice}<p role="status">{notice}</p>{/if}
    {#if error}<p class="error" role="alert">{error}</p>{/if}
  {/if}
</section>

<style>
  .smtp-test { display: grid; gap: var(--space-2); padding: var(--space-4); border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-panel); background: var(--color-surface-2); overflow-wrap: anywhere; }
  h3, p { margin: 0; }
  p { color: var(--color-ink-2); }
  .actions { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  button { justify-self: start; min-height: 44px; border-radius: var(--radius-control); border: var(--border-width) solid var(--color-line-2); color: var(--color-ink-1); background: var(--color-surface-1); padding: var(--space-1) var(--space-3); }
  button:focus-visible { outline: 2px solid var(--color-signal-1); outline-offset: 2px; }
  .primary { border-color: var(--color-signal-1); color: var(--color-signal-1); }
  .error { color: var(--color-status-error); }
</style>
