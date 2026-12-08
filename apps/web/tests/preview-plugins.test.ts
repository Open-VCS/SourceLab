import { describe, expect, it, vi } from 'vitest';

const fetchPluginCatalog = vi.hoisted(() => vi.fn());
vi.mock('$lib/api/preview-plugins', () => ({ fetchPreviewPlugins: fetchPluginCatalog }));

import { previewPlugins, refreshPreviewPlugins } from '$lib/preview-plugins.svelte';

const plugin = (id: 'raster' | 'media' | 'glb', enabled: boolean) => ({ id, name: id, description: id, enabled });
const flush = async () => { await Promise.resolve(); await Promise.resolve(); };

describe('instance preview plugin availability', () => {
  it('preserves active players during a verified refresh but fails closed on a current error', async () => {
    const earlier = Promise.withResolvers<ReturnType<typeof plugin>[]>();
    fetchPluginCatalog.mockResolvedValueOnce([plugin('media', true), plugin('glb', false), plugin('raster', true)]);
    refreshPreviewPlugins();
    expect(previewPlugins.visible('raster')).toBe(false);
    await flush();
    expect(previewPlugins.visible('media')).toBe(true);
    expect(previewPlugins.visible('glb')).toBe(false);

    fetchPluginCatalog.mockReturnValueOnce(earlier.promise).mockRejectedValueOnce(new Error('offline'));
    refreshPreviewPlugins();
    expect(previewPlugins.visible('media')).toBe(true);
    refreshPreviewPlugins();
    await flush();
    earlier.resolve([plugin('raster', true), plugin('media', true), plugin('glb', true)]);
    await flush();
    expect(previewPlugins.visible('raster')).toBe(false);
    expect(previewPlugins.visible('media')).toBe(false);
    expect(previewPlugins.visible('glb')).toBe(false);
  });
});
