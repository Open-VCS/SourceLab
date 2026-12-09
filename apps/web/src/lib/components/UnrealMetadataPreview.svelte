<script lang="ts">
  import { onDestroy } from 'svelte';
  import { z } from 'zod';
  import type { AssetMetadata } from '$lib/api/lore';

  let { repoId, file }: { repoId: string; file: AssetMetadata } = $props();
  const assetLimit = 4 * 1024 * 1024;
  const row = z.object({ name: z.string().max(360), class: z.string().max(360) });
  const validated = z.object({
    savedBy: z.string().min(1).max(32).nullable(), packageName: z.string().max(360), objectVersion: z.number().int(),
    nameCount: z.number().int().nonnegative(), importCount: z.number().int().nonnegative(), exportCount: z.number().int().nonnegative(),
    imports: z.array(row.extend({ package: z.string().max(360) })).max(64), exports: z.array(row).max(64),
  });

  let result = $state<z.infer<typeof validated> | null>(null);
  let error = $state('');
  let busy = $state(false);
  let active: AbortController | null = null;
  let worker: Worker | null = null;
  let timeout: ReturnType<typeof setTimeout> | null = null;

  function cancel() {
    active?.abort();
    active = null;
    worker?.terminate();
    worker = null;
    if (timeout !== null) clearTimeout(timeout);
    timeout = null;
    busy = false;
  }

  onDestroy(cancel);

  async function readBytes(url: string, limit: number, signal: AbortSignal): Promise<ArrayBuffer> {
    const response = await fetch(url, { signal, mode: 'same-origin', redirect: 'error', cache: 'no-store' });
    if (!response.ok || !response.body || Number(response.headers.get('content-length')) > limit) throw new Error('Preview unavailable');
    const stream = response.body.getReader();
    const chunks: Uint8Array<ArrayBufferLike>[] = [];
    let size = 0;
    try {
      for (;;) {
        const { done, value } = await stream.read();
        if (done) break;
        size += value.byteLength;
        if (size > limit) throw new Error('Preview exceeds its byte limit');
        chunks.push(value);
      }
    } finally {
      await stream.cancel().catch(() => undefined);
    }
    const bytes = new Uint8Array(size);
    let offset = 0;
    for (const chunk of chunks) {
      bytes.set(chunk, offset);
      offset += chunk.byteLength;
    }
    return bytes.buffer;
  }

  function fail() {
    cancel();
    error = 'Could not inspect this editor package. It may use an unsupported format or exceed the preview budget. You can still download the original.';
  }

  async function inspect() {
    if (busy || file.size > assetLimit) return;
    const controller = new AbortController();
    active = controller;
    busy = true;
    result = null;
    error = '';
    const query = new URLSearchParams({ path: file.path, revision: file.revision });
    timeout = setTimeout(fail, 32_000);
    try {
      const [asset, wasm] = await Promise.all([
        readBytes(`/api/v1/repos/${encodeURIComponent(repoId)}/unreal-metadata-preview?${query}`, assetLimit, controller.signal),
        readBytes('/unreal-metadata.wasm', 512 * 1024, controller.signal),
      ]);
      if (active !== controller) return;
      if (timeout !== null) clearTimeout(timeout);
      timeout = setTimeout(fail, 2_000);
      worker = new Worker('/unreal-metadata-worker.js');
      worker.onmessage = (event) => {
        if (active !== controller) return;
        const parsed = validated.safeParse(event.data?.value);
        if (event.data?.ok !== true || !parsed.success) {
          fail();
          return;
        }
        result = parsed.data;
        cancel();
      };
      worker.onerror = () => { if (active === controller) fail(); };
      worker.postMessage({ asset, wasm }, [asset, wasm]);
    } catch {
      if (active === controller) fail();
    }
  }
</script>

<section aria-label="Unreal package metadata" class="metadata">
  {#if file.size > assetLimit}
    <p>This Unreal package exceeds the 4 MiB metadata preview limit.</p>
  {:else if busy}
    <p role="status">Loading pinned Unreal package metadata…</p>
    <button type="button" onclick={cancel}>Cancel inspection</button>
  {:else if result}
    <header>
      <h4>Unreal package metadata</h4>
      <button type="button" onclick={() => { result = null; }}>Close metadata</button>
    </header>
    <dl>
      <dt>Saved by</dt><dd>{result.savedBy ? `Unreal Engine ${result.savedBy}` : 'Not recorded in this package'}</dd>
      {#if result.packageName}<dt>Package</dt><dd><code>{result.packageName}</code></dd>{/if}
      <dt>Object version</dt><dd>{result.objectVersion}</dd>
      <dt>Names</dt><dd>{result.nameCount}</dd>
      <dt>Imports</dt><dd>{result.importCount}</dd>
      <dt>Exports</dt><dd>{result.exportCount}</dd>
    </dl>
    <details>
      <summary>Imports ({result.importCount})</summary>
      {#if result.importCount > result.imports.length}<p>Showing the first {result.imports.length} entries.</p>{/if}
      <ul>{#each result.imports as entry}<li>{entry.name} · {entry.class}{entry.package ? ` · ${entry.package}` : ''}</li>{/each}</ul>
    </details>
    <details>
      <summary>Exports ({result.exportCount})</summary>
      {#if result.exportCount > result.exports.length}<p>Showing the first {result.exports.length} entries.</p>{/if}
      <ul>{#each result.exports as entry}<li>{entry.name} · {entry.class}</li>{/each}</ul>
    </details>
  {:else}
    <button type="button" onclick={inspect}>Inspect Unreal package</button>
    {#if error}<p role="status">{error}</p>{/if}
  {/if}
</section>

<style>
  .metadata { display: grid; gap: var(--space-3); min-width: 0; overflow-wrap: anywhere; }
  h4, p, dl { margin: 0; }
  header { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--space-2); }
  dl { display: grid; grid-template-columns: minmax(5rem, max-content) minmax(0, 1fr); gap: var(--space-2); }
  dd { margin: 0; color: var(--color-ink-2); }
  button { justify-self: start; padding: var(--space-2) var(--space-3); font: inherit; color: var(--color-ink-1); background: var(--color-surface-2); border: 1px solid var(--color-line-1); border-radius: var(--radius-control); }
  summary { cursor: pointer; color: var(--color-ink-1); }
</style>
