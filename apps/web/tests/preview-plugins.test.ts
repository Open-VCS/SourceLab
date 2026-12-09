import { beforeEach, describe, expect, it, vi } from 'vitest';

const fetchPluginCatalog = vi.hoisted(() => vi.fn());
vi.mock('$lib/api/preview-plugins', () => ({ fetchPreviewPlugins: fetchPluginCatalog }));

const loadStore = () => import('$lib/preview-plugins.svelte');
const plugin = (id: 'raster' | 'media' | 'glb', enabled: boolean) => ({ id, name: id, description: id, enabled });

const catalog = (plugins: ReturnType<typeof plugin>[], markdown_extensions: string[] = []) => ({ plugins, markdown_extensions });

describe('instance preview plugin availability', () => {
  beforeEach(() => {
    vi.resetModules();
    fetchPluginCatalog.mockReset();
  });

  it('coalesces pending reads and refreshes again immediately after completion', async () => {
    const { previewPlugins, refreshPreviewPlugins } = await loadStore();
    const first = Promise.withResolvers<ReturnType<typeof catalog>>();
    fetchPluginCatalog.mockReturnValueOnce(first.promise).mockResolvedValueOnce(catalog([plugin('raster', false)]));
    const navigation = refreshPreviewPlugins();
    expect(refreshPreviewPlugins()).toBe(navigation);
    expect(fetchPluginCatalog).toHaveBeenCalledTimes(1);
    expect(previewPlugins.visible('raster')).toBe(false);

    first.resolve(catalog([plugin('raster', true)]));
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
    const earlier = Promise.withResolvers<ReturnType<typeof catalog>>();
    const afterSave = Promise.withResolvers<ReturnType<typeof catalog>>();
    fetchPluginCatalog
      .mockResolvedValueOnce(catalog([plugin('media', true), plugin('glb', false), plugin('raster', true)]))
      .mockReturnValueOnce(earlier.promise)
      .mockReturnValueOnce(afterSave.promise);
    await refreshPreviewPlugins();

    const older = refreshPreviewPlugins();
    const staleSignal = fetchPluginCatalog.mock.calls[1]?.[0] as AbortSignal | undefined;
    const current = refreshPreviewPlugins({ force: true });
    expect(staleSignal?.aborted).toBe(true);
    expect(refreshPreviewPlugins()).toBe(current);
    expect(previewPlugins.visible('media')).toBe(true);

    earlier.resolve(catalog([plugin('media', false), plugin('glb', true)]));
    await older;
    expect(previewPlugins.visible('media')).toBe(true);
    expect(previewPlugins.visible('glb')).toBe(false);
    expect(refreshPreviewPlugins()).toBe(current);
    expect(fetchPluginCatalog).toHaveBeenCalledTimes(3);

    afterSave.resolve(catalog([plugin('media', false), plugin('glb', true)]));
    await current;
    expect(previewPlugins.visible('media')).toBe(false);
    expect(previewPlugins.visible('glb')).toBe(true);
  });

  it('expires an unresponsive read without blocking another navigation', async () => {
    const { previewPlugins, refreshPreviewPlugins } = await loadStore();
    vi.useFakeTimers();
    try {
      const hung = Promise.withResolvers<ReturnType<typeof catalog>>();
      fetchPluginCatalog
        .mockResolvedValueOnce(catalog([plugin('media', true)]))
        .mockReturnValueOnce(hung.promise)
        .mockResolvedValueOnce(catalog([plugin('raster', true)]));
      await refreshPreviewPlugins();
      const stale = refreshPreviewPlugins();
      const staleSignal = fetchPluginCatalog.mock.calls[1]?.[0] as AbortSignal | undefined;
      await vi.advanceTimersByTimeAsync(8000);
      expect(staleSignal?.aborted).toBe(true);
      expect(previewPlugins.visible('media')).toBe(false);
      await refreshPreviewPlugins();
      hung.resolve(catalog([plugin('media', true)]));
      await stale;
      expect(previewPlugins.visible('media')).toBe(false);
      expect(previewPlugins.visible('raster')).toBe(true);
      expect(fetchPluginCatalog).toHaveBeenCalledTimes(3);
    } finally {
      vi.useRealTimers();
    }
  });

  it('applies only current filename extensions and keeps built-in gates independent', async () => {
    const { previewPlugins, refreshPreviewPlugins } = await loadStore();
    fetchPluginCatalog.mockResolvedValueOnce(catalog([plugin('media', false)], ['notes']))
      .mockResolvedValueOnce(catalog([plugin('media', true)]));
    await refreshPreviewPlugins();
    expect(previewPlugins.rendersMarkdown('folder/Read Me.NOTES')).toBe(true);
    expect(previewPlugins.rendersMarkdown('folder.notes/README')).toBe(false);
    expect(previewPlugins.rendersMarkdown('chapter.notes.txt')).toBe(false);
    expect(previewPlugins.visible('media')).toBe(false);
    await refreshPreviewPlugins({ force: true });
    expect(previewPlugins.rendersMarkdown('folder/Read Me.NOTES')).toBe(false);
    expect(previewPlugins.visible('media')).toBe(true);
  });

  it('fails closed on a current error, and allows a later read', async () => {
    const { previewPlugins, refreshPreviewPlugins } = await loadStore();
    fetchPluginCatalog
      .mockResolvedValueOnce(catalog([plugin('media', true)]))
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce(catalog([plugin('media', true)]));
    await refreshPreviewPlugins();
    const failure = refreshPreviewPlugins();
    expect(previewPlugins.visible('media')).toBe(true);
    await failure;
    expect(previewPlugins.visible('media')).toBe(false);
    await refreshPreviewPlugins();
    expect(previewPlugins.visible('media')).toBe(true);
  });
});
