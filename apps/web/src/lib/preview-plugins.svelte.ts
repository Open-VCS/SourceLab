import { fetchPreviewPlugins, type PreviewPlugin, type PreviewPluginId } from '$lib/api/preview-plugins';

let enabled = $state<PreviewPlugin[]>([]);
let latest: AbortController | undefined;

export const previewPlugins = {
  visible(id: PreviewPluginId): boolean {
    return enabled.some((plugin) => plugin.id === id && plugin.enabled);
  },
};

export function refreshPreviewPlugins(): void {
  latest?.abort();
  const request = new AbortController();
  latest = request;
  const deadline = setTimeout(() => request.abort(), 8000);
  void fetchPreviewPlugins(request.signal).then((plugins) => {
    if (latest === request && !request.signal.aborted) enabled = plugins;
  }, () => {
    // Fail closed if the latest live instance configuration cannot be verified.
    if (latest === request) enabled = [];
  }).finally(() => clearTimeout(deadline));
}
