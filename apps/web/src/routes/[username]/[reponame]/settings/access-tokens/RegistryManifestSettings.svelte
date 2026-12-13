<script lang="ts">
  import { inspectRegistryManifest, type RegistryManifest } from '$lib/api/repository-registry-manifest';
  import SettingsPanel from '$lib/components/SettingsPanel.svelte';
  import { formatBinaryBytes } from '$lib/format-bytes';

  let { repoId }: { repoId: string } = $props();
  let image = $state('');
  let reference = $state('');
  let result = $state<{ image: string; reference: string; metadata: RegistryManifest }>();
  let error = $state('');
  let busy = $state(false);
  let current: AbortController | undefined;

  $effect(() => {
    void repoId;
    return () => current?.abort();
  });

  async function inspect(event: SubmitEvent) {
    event.preventDefault();
    if (busy) return;
    const selected = { image: image.trim(), reference: reference.trim() };
    if (!selected.image || !selected.reference) return;
    const request = new AbortController();
    current = request;
    busy = true;
    error = '';
    result = undefined;
    try {
      const metadata = await inspectRegistryManifest(repoId, selected.image, selected.reference, request.signal);
      if (!request.signal.aborted) result = { ...selected, metadata };
    } catch (cause) {
      if (!request.signal.aborted) error = cause instanceof Error ? cause.message : 'Could not inspect this image.';
    } finally {
      if (!request.signal.aborted) busy = false;
    }
  }
</script>

<SettingsPanel heading="registry-manifest" title="Inspect a container image"
  description="Look up a known tag or digest inside this repository’s registry namespace. No registry credential is needed in the browser.">
  <form onsubmit={inspect}>
    <label>Image name <input bind:value={image} placeholder="build/tools" maxlength="216" required disabled={busy} /></label>
    <label>Tag or manifest digest <input bind:value={reference} placeholder="latest" maxlength="140" required disabled={busy} /></label>
    <button type="submit" disabled={busy || !image.trim() || !reference.trim()}>{busy ? 'Inspecting…' : 'Inspect image'}</button>
  </form>
  {#if error}<p role="alert">{error}</p>{/if}
  {#if result}
    <section aria-label="Manifest metadata" aria-live="polite">
      <p><strong>{result.image}</strong> <code>{result.reference}</code></p>
      <dl>
        <dt>Manifest digest</dt><dd><code>{result.metadata.digest}</code></dd>
        <dt>Media type</dt><dd><code>{result.metadata.media_type}</code></dd>
        <dt>Manifest size</dt><dd>{result.metadata.size === null ? 'Not reported' : formatBinaryBytes(result.metadata.size)}</dd>
      </dl>
      <small>This is the manifest size, not the total size of the image layers.</small>
    </section>
  {/if}
</SettingsPanel>

<style>
  form, label { display: grid; min-width: 0; gap: var(--space-2); }
  button { justify-self: start; }
  section { overflow-wrap: anywhere; }
  dl { display: grid; gap: var(--space-1) var(--space-3); grid-template-columns: auto minmax(0, 1fr); }
  dt { color: var(--color-ink-2); }
  dd { margin: 0; }
</style>
