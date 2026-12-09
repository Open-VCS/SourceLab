import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import MediaAssetPreview from '$lib/components/MediaAssetPreview.svelte';
import UnrealMetadataPreview from '$lib/components/UnrealMetadataPreview.svelte';
import { inspectUnrealPackage, unrealPreviewByteLimit } from '$lib/api/unreal-preview';

vi.mock('$lib/api/unreal-preview', async (original) => ({
  ...(await original<typeof import('$lib/api/unreal-preview')>()),
  inspectUnrealPackage: vi.fn(),
}));

const inspect = vi.mocked(inspectUnrealPackage);
const revision = 'a'.repeat(64);
const asset = (path: string, size = 1024) => ({ path, size, revision });

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  inspect.mockReset();
});

describe('inline file previews', () => {
  it('shows a paused WebM player on entry and releases it when removed', () => {
    const pause = vi.spyOn(HTMLMediaElement.prototype, 'pause').mockImplementation(() => {});
    const load = vi.spyOn(HTMLMediaElement.prototype, 'load').mockImplementation(() => {});
    const { container, unmount } = render(MediaAssetPreview, { repoId: 'repo', file: asset('clip.webm') });
    const video = container.querySelector('video');
    if (!video) throw new Error('Inline video is missing');
    expect(video.controls).toBe(true);
    expect(video.autoplay).toBe(false);
    expect(video.paused).toBe(true);
    expect(video.preload).toBe('metadata');
    expect(screen.queryByRole('button', { name: 'Open video preview' })).toBeNull();
    expect(new URL(video.src).searchParams.get('revision')).toBe(revision);
    unmount();
    expect(pause).toHaveBeenCalledOnce();
    expect(load).toHaveBeenCalledOnce();
    expect(video.getAttribute('src')).toBeNull();
  });

  it('keeps normal audio and comparison video explicitly deferred', () => {
    const audio = render(MediaAssetPreview, { repoId: 'repo', file: asset('clip.wav') });
    expect(audio.container.querySelector('audio')).toBeNull();
    expect(screen.getByRole('button', { name: 'Open audio preview' })).toBeTruthy();
    const comparison = render(MediaAssetPreview, { repoId: 'repo', file: asset('clip.webm'), side: 'Before' });
    expect(comparison.container.querySelector('video')).toBeNull();
    expect(screen.getByRole('button', { name: 'Load before video' })).toBeTruthy();
  });

  it('inspects the selected Unreal asset once on mount and aborts when it closes', async () => {
    const file = asset('asset.uasset');
    inspect.mockImplementation(() => new Promise(() => {}));
    const { unmount } = render(UnrealMetadataPreview, { repoId: 'repo', file });
    await waitFor(() => expect(inspect).toHaveBeenCalledExactlyOnceWith('repo', file, expect.any(AbortSignal), false, true, true));
    expect(screen.queryByRole('button', { name: 'Inspect Unreal package' })).toBeNull();
    const first = inspect.mock.calls[0];
    if (!first) throw new Error('Initial inspection did not run');
    unmount();
    expect(first[2].aborted).toBe(true);
  });

  it('keeps size checks and exposes retry only after failed Unreal inspection', async () => {
    const oversized = render(UnrealMetadataPreview, { repoId: 'repo', file: asset('large.umap', unrealPreviewByteLimit + 1) });
    expect(oversized.getByText(/exceeds the 4 MiB/)).toBeTruthy();
    expect(inspect).not.toHaveBeenCalled();
    oversized.unmount();

    inspect.mockRejectedValue(new Error('Unsupported test package'));
    render(UnrealMetadataPreview, { repoId: 'repo', file: asset('failed.uasset') });
    await fireEvent.click(await screen.findByRole('button', { name: 'Retry inspection' }));
    await waitFor(() => expect(inspect).toHaveBeenCalledTimes(2));
  });
});
