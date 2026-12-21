<script lang="ts">
  import { onDestroy } from 'svelte';

  let { url, revision }: { url: string; revision: string } = $props();
  let open = $state(false);
  let loading = $state(false);
  let error = $state('');
  let receipt = $state<{ sha: string; bytes: number } | null>(null);
  let active: AbortController | undefined;
  onDestroy(() => active?.abort());

  async function toggle() {
    active?.abort();
    open = !open;
    receipt = null;
    error = '';
    if (!open) { loading = false; return; }
    const controller = new AbortController();
    active = controller;
    loading = true;
    try {
      const response = await fetch(url, { method: 'HEAD', credentials: 'same-origin', cache: 'no-store', signal: controller.signal });
      const sha = response.headers.get('X-SourceLab-CI-Content-SHA256') ?? '';
      const bytes = Number(response.headers.get('Content-Length'));
      if (!response.ok || response.headers.get('X-SourceLab-CI-Revision') !== revision || !/^[a-f0-9]{64}$/.test(sha) || !Number.isSafeInteger(bytes) || bytes < 1) {
        throw new Error('The receipt is unavailable. Refresh jobs and try again.');
      }
      if (!controller.signal.aborted) receipt = { sha, bytes };
    } catch {
      if (!controller.signal.aborted) error = 'The receipt is unavailable. Refresh jobs and try again.';
    } finally {
      if (!controller.signal.aborted) loading = false;
    }
  }
</script>

<button class="button" type="button" aria-expanded={open} onclick={toggle}>{open ? 'Hide checksum' : 'Show checksum'}</button>
{#if open}
  <div class="receipt" aria-live="polite">
    {#if loading}Loading artifact receipt…
    {:else if error}{error}
    {:else if receipt}<strong>Artifact SHA-256</strong> <code>{receipt.sha}</code><span>{receipt.bytes.toLocaleString()} bytes</span>{/if}
  </div>
{/if}

<style>
  .receipt { flex-basis: 100%; min-width: 0; display: grid; gap: var(--space-1); padding: var(--space-2); background: var(--color-surface-2); border-radius: var(--radius-control); }
  code { user-select: all; overflow-wrap: anywhere; font-family: var(--font-mono); }
</style>
