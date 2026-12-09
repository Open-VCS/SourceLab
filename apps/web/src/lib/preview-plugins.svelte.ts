import { fetchPreviewPlugins, type PreviewPlugin, type PreviewPluginId } from '$lib/api/preview-plugins';

let enabled = $state<PreviewPlugin[]>([]);
let pending: { controller: AbortController; done: Promise<void> } | undefined;

export const previewPlugins = {
  visible(id: PreviewPluginId): boolean {
    return enabled.some((plugin) => plugin.id === id && plugin.enabled);
  },
};

export function refreshPreviewPlugins({ force = false }: { force?: boolean } = {}): Promise<void> {
  if (pending && !force) return pending.done;
  pending?.controller.abort();
  const controller = new AbortController();
  const request = { controller, done: Promise.resolve() };
  pending = request;
  request.done = readPreviewPlugins(request);
  return request.done;
}

async function readPreviewPlugins(request: NonNullable<typeof pending>): Promise<void> {
  const { controller } = request;
  const deadline = setTimeout(() => {
    controller.abort();
    if (pending === request) {
      enabled = [];
      pending = undefined;
    }
  }, 8000);
  try {
    const plugins = await fetchPreviewPlugins(controller.signal);
    if (pending === request && !controller.signal.aborted) enabled = plugins;
  } catch {
    // Keep a known player open while loading, but fail closed if the current
    // live instance configuration cannot be verified.
    if (pending === request) enabled = [];
  } finally {
    clearTimeout(deadline);
    if (pending === request) pending = undefined;
  }
}
