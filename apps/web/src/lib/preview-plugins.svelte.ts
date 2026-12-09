import { fetchPreviewPlugins, type PreviewPlugin, type PreviewPluginId } from '$lib/api/preview-plugins';

let enabled = $state<PreviewPlugin[]>([]);
let markdownExtensions = $state<string[]>([]);
let pending: { controller: AbortController; done: Promise<void> } | undefined;

export const previewPlugins = {
  rendersMarkdown(path: string): boolean {
    const extension = path.split('/').at(-1)?.match(/\.([a-z][a-z0-9_-]{0,15})$/i)?.[1];
    return extension !== undefined && markdownExtensions.includes(extension.toLowerCase());
  },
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
      markdownExtensions = [];
      pending = undefined;
    }
  }, 8000);
  try {
    const catalog = await fetchPreviewPlugins(controller.signal);
    if (pending === request && !controller.signal.aborted) {
      enabled = catalog.plugins;
      markdownExtensions = catalog.markdown_extensions;
    }
  } catch {
    // Keep a known player open while loading, but fail closed if the current
    // live instance configuration cannot be verified.
    if (pending === request) {
      enabled = [];
      markdownExtensions = [];
    }
  } finally {
    clearTimeout(deadline);
    if (pending === request) pending = undefined;
  }
}
