import { z } from 'zod';
import { requestJson } from './request';

export const previewPluginIds = ['raster', 'media', 'glb', 'unreal'] as const;
export type PreviewPluginId = typeof previewPluginIds[number];
const pluginSchema = z.object({
  id: z.enum(previewPluginIds),
  name: z.string().min(1),
  description: z.string().min(1),
  enabled: z.boolean(),
});
const catalogSchema = z.object({
  plugins: z.array(pluginSchema).length(previewPluginIds.length)
    .refine((plugins) => new Set(plugins.map((plugin) => plugin.id)).size === previewPluginIds.length),
});
export type PreviewPlugin = z.infer<typeof pluginSchema>;

export async function fetchPreviewPlugins(signal: AbortSignal): Promise<PreviewPlugin[]> {
  const payload = await requestJson('/api/v1/preview-plugins', { cache: 'no-store', signal });
  return catalogSchema.parse(payload).plugins;
}
