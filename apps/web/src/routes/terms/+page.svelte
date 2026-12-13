<script lang="ts">
  import { resolve } from '$app/paths';
  import { onMount } from 'svelte';
  import MarkdownView from '$lib/components/MarkdownView.svelte';
  import { acceptWebPolicy, readWebPolicy, type WebPolicy } from '$lib/api/web-policy';
  import { authState, signOut } from '$lib/auth.svelte';

  let policy = $state<WebPolicy>();
  let agreed = $state(false);
  let busy = $state(false);
  let loading = $state(true);
  let error = $state('');
  const signin = `${resolve('/sign-in')}?return_to=${encodeURIComponent('/terms')}`;

  async function read(signal?: AbortSignal) {
    loading = true; agreed = false;
    try { policy = await readWebPolicy(false, signal); }
    catch (cause) { if (!signal?.aborted) error = cause instanceof Error ? cause.message : 'Unable to load the policy.'; }
    finally { if (!signal?.aborted) loading = false; }
  }

  onMount(() => {
    const request = new AbortController();
    void read(request.signal);
    return () => request.abort();
  });

  async function agree(event: SubmitEvent) {
    event.preventDefault();
    if (!policy?.required || !agreed || busy) return;
    busy = true; error = '';
    try {
      await acceptWebPolicy(policy.revision);
      window.location.assign(resolve('/'));
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Unable to accept the policy.';
      await read();
    } finally { busy = false; }
  }

  async function leave() {
    await signOut();
    if (!authState.error) window.location.assign(resolve('/sign-in'));
    else error = authState.error;
  }
</script>

<svelte:head><title>Terms of Service and Privacy Policy · SourceLab</title></svelte:head>

<section class="policy" aria-labelledby="policy-title">
  <header><h1 id="policy-title">Terms of Service and Privacy Policy</h1></header>
  {#if error}<p role="alert">{error}</p>{/if}
  {#if loading}
    <p role="status">Loading policy…</p>
  {:else if policy?.markdown}
    <div class="document"><MarkdownView source={policy.markdown} compact /></div>
    {#if policy.required && policy.signed_in && !policy.accepted}
      <form onsubmit={agree}>
        <label><input type="checkbox" required bind:checked={agreed} /> I accept the Terms of Service and Privacy Policy.</label>
        <div class="actions">
          <button type="submit" class="primary" disabled={busy || !agreed}>Accept and continue</button>
          <button type="button" onclick={leave} disabled={busy}>Sign out</button>
        </div>
      </form>
    {:else if policy.required && !policy.signed_in}
      <p><a href={signin}>Sign in</a> to accept this policy.</p>
    {:else if policy.accepted}
      <p>You have accepted this version. <a href={resolve('/')}>Continue to SourceLab</a>.</p>
    {/if}
  {:else if !error}
    <p>This instance has not published a policy document.</p>
  {:else}
    <button type="button" onclick={() => { error = ''; void read(); }}>Retry</button>
  {/if}
</section>

<style>
  .policy { width: min(70rem, calc(100% - var(--space-5) * 2)); margin: var(--space-6) auto; display: grid; gap: var(--space-4); }
  h1, p { margin: 0; }
  .document { border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); padding: var(--space-4); background: var(--color-surface-1); min-width: 0; }
  form { display: grid; gap: var(--space-4); }
  label { display: flex; align-items: start; gap: var(--space-2); }
  input { margin: .22em 0 0; }
  .actions { display: flex; flex-wrap: wrap; gap: var(--space-3); }
  button { justify-self: start; min-height: 42px; border: var(--border-width) solid var(--color-line-1); border-radius: var(--radius-control); background: var(--color-surface-2); color: var(--color-ink-1); padding-inline: var(--space-3); font: inherit; }
  button.primary, a { color: var(--color-signal-1); }
  button:disabled { opacity: .5; }
  [role='alert'] { color: var(--color-danger-1, var(--color-ink-1)); }
</style>
