import { beforeEach, describe, expect, it, vi } from 'vitest';

const fetchPluginCatalog = vi.hoisted(() => vi.fn());
vi.mock('$lib/api/preview-plugins', () => ({ fetchPreviewPlugins: fetchPluginCatalog }));

const loadStore = () => import('$lib/preview-plugins.svelte');
const plugin = (id: 'raster' | 'media' | 'glb', enabled: boolean) => ({ id, name: id, description: id, enabled });

describe('instance preview plugin availability', () => {
  beforeEach(() => {
    vi.resetModules();
    fetchPluginCatalog.mockReset();
  });

  it('coalesces pending reads and refreshes again immediately after completion', async () => {
    const { previewPlugins, refreshPreviewPlugins } = await loadStore();
    const first = Promise.withResolvers<ReturnType<typeof plugin>[]>();
    fetchPluginCatalog.mockReturnValueOnce(first.promise).mockResolvedValueOnce([plugin('raster', false)]);
    const navigation = refreshPreviewPlugins();
    expect(refreshPreviewPlugins()).toBe(navigation);
    expect(fetchPluginCatalog).toHaveBeenCalledTimes(1);
    expect(previewPlugins.visible('raster')).toBe(false);

    first.resolve([plugin('raster', true)]);
    await navigation;
    expect(previewPlugins.visible('raster')).toBe(true);
    const nextNavigation = refreshPreviewPlugins();
    expect(fetchPluginCatalog).toHaveBeenCalledTimes(2);
    expect(previewPlugins.visible('raster')).toBe(true);
    await nextNavigation;
    expect(previewPlugins.visible('raster')).toBe(false);
  });

  it('forces a newer read after saving and ignores stale results even if abort is ignored', async () => {
    const { previewPlugins, refreshPreviewPlugins } = await loadStore();
    const earlier = Promise.withResolvers<ReturnType<typeof plugin>[]>();
    const afterSave = Promise.withResolvers<ReturnType<typeof plugin>[]>();
    fetchPluginCatalog
      .mockResolvedValueOnce([plugin('media', true), plugin('glb', false), plugin('raster', true)])
      .mockReturnValueOnce(earlier.promise)
      .mockReturnValueOnce(afterSave.promise);
    await refreshPreviewPlugins();

    const older = refreshPreviewPlugins();
    const staleSignal = fetchPluginCatalog.mock.calls[1]?.[0] as AbortSignal | undefined;
    const current = refreshPreviewPlugins({ force: true });
    expect(staleSignal?.aborted).toBe(true);
    expect(refreshPreviewPlugins()).toBe(current);
    expect(previewPlugins.visible('media')).toBe(true);

    earlier.resolve([plugin('media', false), plugin('glb', true)]);
    await older;
    expect(previewPlugins.visible('media')).toBe(true);
    expect(previewPlugins.visible('glb')).toBe(false);
    expect(refreshPreviewPlugins()).toBe(current);
    expect(fetchPluginCatalog).toHaveBeenCalledTimes(3);

    afterSave.resolve([plugin('media', false), plugin('glb', true)]);
    await current;
    expect(previewPlugins.visible('media')).toBe(false);
    expect(previewPlugins.visible('glb')).toBe(true);
  });

  it('expires an unresponsive read without blocking another navigation', async () => {
    const { previewPlugins, refreshPreviewPlugins } = await loadStore();
    vi.useFakeTimers();
    try {
      const hung = Promise.withResolvers<ReturnType<typeof plugin>[]>();
      fetchPluginCatalog
        .mockResolvedValueOnce([plugin('media', true)])
        .mockReturnValueOnce(hung.promise)
        .mockResolvedValueOnce([plugin('raster', true)]);
      await refreshPreviewPlugins();
      const stale = refreshPreviewPlugins();
      const staleSignal = fetchPluginCatalog.mock.calls[1]?.[0] as AbortSignal | undefined;
      await vi.advanceTimersByTimeAsync(8000);
      expect(staleSignal?.aborted).toBe(true);
      expect(previewPlugins.visible('media')).toBe(false);
      await refreshPreviewPlugins();
      hung.resolve([plugin('media', true)]);
      await stale;
      expect(previewPlugins.visible('media')).toBe(false);
      expect(previewPlugins.visible('raster')).toBe(true);
      expect(fetchPluginCatalog).toHaveBeenCalledTimes(3);
    } finally {
      vi.useRealTimers();
    }
  });

  it('fails closed on a current error, and allows a later read', async () => {
    const { previewPlugins, refreshPreviewPlugins } = await loadStore();
    fetchPluginCatalog
      .mockResolvedValueOnce([plugin('media', true)])
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce([plugin('media', true)]);
    await refreshPreviewPlugins();
    const failure = refreshPreviewPlugins();
    expect(previewPlugins.visible('media')).toBe(true);
    await failure;
    expect(previewPlugins.visible('media')).toBe(false);
    await refreshPreviewPlugins();
    expect(previewPlugins.visible('media')).toBe(true);
  });
});
