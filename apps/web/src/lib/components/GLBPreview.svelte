<script lang="ts">
import { onMount } from 'svelte';
import { type FileResponse, rawFileUrl } from '$lib/api/lore';

let { repoId, file, showDownload = true }: {
  repoId: string;
  file: Pick<FileResponse, 'path' | 'revision' | 'size'>;
  showDownload?: boolean;
} = $props();
const cap = 8 * 1024 * 1024;
const oversized = $derived((file.size ?? 0) > cap);
let open = $state(false);
let loading = $state(false);
let message = $state('');
let frame = $state<HTMLIFrameElement>();
let resetButton = $state<HTMLButtonElement>();
let request: AbortController | undefined;
let queued: ArrayBuffer | undefined;
let channel: MessagePort | undefined;
let frameReady = false;
let deadline: ReturnType<typeof setTimeout> | undefined;

function clearResources() {
  request?.abort();
  request = undefined;
  channel?.close();
  channel = undefined;
  queued = undefined;
  frameReady = false;
  clearTimeout(deadline);
}

function fail(reason: string) {
  clearResources();
  open = false;
  loading = false;
  message = reason;
}

function close() {
  clearResources();
  open = false;
  loading = false;
  message = '';
  requestAnimationFrame(() => resetButton?.focus());
}

function deliver() {
  if (!frameReady || !frame?.contentWindow || !queued || channel) return;
  const pair = new MessageChannel();
  channel = pair.port1;
  pair.port1.onmessage = (event) => {
    if (!open) return;
    if (event.data?.kind === 'ready') {
      clearTimeout(deadline);
      loading = false;
      message = 'Geometry ready. Colors show surface direction, not model materials.';
    } else if (event.data?.kind === 'graphics-unavailable') {
      fail('3D graphics are unavailable in this browser.');
    } else if (event.data?.kind === 'unsupported') {
      fail('This model is not supported. The viewer accepts only simple, untextured static GLB geometry.');
    }
  };
  frame.contentWindow.postMessage(queued, '*', [pair.port2, queued]);
  queued = undefined;
}

onMount(() => {
  function listen(event: MessageEvent) {
    if (!open || event.origin !== 'null' || event.source !== frame?.contentWindow ||
      event.data !== 'sourcelab-glb-frame-ready') return;
    frameReady = true;
    deliver();
  }
  window.addEventListener('message', listen);
  return () => {
    window.removeEventListener('message', listen);
    clearResources();
  };
});

async function start() {
  clearResources();
  open = true;
  loading = true;
  message = 'Loading pinned geometry…';
  const controller = new AbortController();
  request = controller;
  deadline = setTimeout(() => fail('The geometry preview timed out.'), 35000);
  try {
    const query = new URLSearchParams({ path: file.path, revision: file.revision });
    const response = await fetch(`/api/v1/repos/${encodeURIComponent(repoId)}/glb-preview?${query}`, {
      signal: controller.signal, redirect: 'error', credentials: 'same-origin', cache: 'no-store',
    });
    if (!response.ok || response.headers.get('content-type') !== 'model/gltf-binary' || !response.body) {
      fail(response.status === 413 ? 'This file exceeds the 8 MiB preview limit.' : 'This pinned geometry is unavailable.');
      return;
    }
    const body = response.body.getReader();
    const expected = Number(response.headers.get('Content-Length'));
    if (!Number.isSafeInteger(expected) || expected < 32 || expected > cap) {
      await body.cancel();
      fail('This file does not meet the geometry preview limits.');
      return;
    }
    const data = new Uint8Array(expected);
    let offset = 0;
    for (;;) {
      const { value, done } = await body.read();
      if (done) break;
      if (offset + value.length > expected) {
        await body.cancel();
        fail('This file does not meet the geometry preview limits.');
        return;
      }
      data.set(value, offset);
      offset += value.length;
    }
    if (request !== controller) return;
    if (offset !== expected) { fail('The pinned geometry could not be read in full.'); return; }
    queued = data.buffer;
    deliver();
  } catch {
    if (!controller.signal.aborted) fail('The pinned geometry could not be loaded.');
  }
}
</script>

<section class="geometry-preview" aria-label="3D geometry preview">
  {#if oversized}
    <p>This file exceeds the 8 MiB preview limit. You can still download the original.</p>
  {:else if open}
    <button type="button" onclick={close}>Close 3D preview</button>
    <iframe bind:this={frame} title="Isolated 3D geometry viewer" src="/isolated-glb.html" sandbox="allow-scripts" referrerpolicy="no-referrer" aria-busy={loading}></iframe>
  {:else}
    <button bind:this={resetButton} type="button" onclick={start}>Open 3D preview</button>
  {/if}
  {#if message}<p role="status">{message}</p>{/if}
  {#if showDownload}<a href={rawFileUrl(repoId, file.path, file.revision, true)}>Download original</a>{/if}
</section>

<style>
  .geometry-preview { display: grid; gap: .75rem; justify-items: start; min-width: 0; padding: 1rem; }
  iframe { display: block; width: min(100%, 48rem); height: clamp(16rem, 55vh, 35rem); border: 1px solid currentColor; border-radius: .5rem; }
  button { font: inherit; color: inherit; cursor: pointer; }
  p { margin: 0; overflow-wrap: anywhere; }
</style>
