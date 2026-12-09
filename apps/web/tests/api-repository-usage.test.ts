import { afterEach, describe, expect, it, vi } from 'vitest';

import {
  fetchRepositoryUsage,
  repositoryUsageSchema,
} from '$lib/api/repository-usage';

const report = {
  branch: 'main',
  revision: 'a'.repeat(64),
  measured_at: '2026-12-07T18:33:00.123456789Z',
  bytes: 14336,
  files: 3,
  excluded_entries: 0,
  groups: [
    { kind: 'directory', name: 'assets', bytes: 12288, files: 2 },
    { kind: 'root', name: '', bytes: 2048, files: 1 },
  ],
};

afterEach(() => vi.unstubAllGlobals());

describe('repository usage API', () => {
  it('validates the pinned report and requires groups to sum to the measured total', () => {
    expect(repositoryUsageSchema.parse(report)).toEqual(report);
    expect(
      repositoryUsageSchema.safeParse({ ...report, files: 4 }).success,
    ).toBe(false);
    expect(
      repositoryUsageSchema.safeParse({ ...report, bytes: -1 }).success,
    ).toBe(false);
  });

  it('accepts legacy reports and validates complete file-type totals', () => {
    const typed = {
      ...report,
      file_types: {
        measurement_id: '7a5afc24-fb4c-4c89-bb71-db624966aecc',
        total: 2, page: 1, pages: 1,
        groups: [
          { extension: '.png', bytes: 12288, files: 2 },
          { extension: '', bytes: 2048, files: 1 },
        ],
      },
    };
    expect(repositoryUsageSchema.parse(typed)).toEqual(typed);
    expect(repositoryUsageSchema.safeParse({
      ...typed,
      file_types: { ...typed.file_types, total: 1, groups: typed.file_types.groups.slice(0, 1) },
    }).success).toBe(false);
    expect(repositoryUsageSchema.safeParse({
      ...typed, file_types: { ...typed.file_types, page: 2 },
    }).success).toBe(false);
  });

  it('requests the exact server-side page from the selected measurement', async () => {
    const fetch = vi.fn().mockResolvedValue(Response.json(report));
    vi.stubGlobal('fetch', fetch);
    const { signal } = new AbortController();
    await fetchRepositoryUsage('repo ID', signal, {
      measurement: '7a5afc24-fb4c-4c89-bb71-db624966aecc', page: 2,
    });
    expect(fetch).toHaveBeenCalledWith(
      '/api/v1/repos/repo%20ID/usage?measurement=7a5afc24-fb4c-4c89-bb71-db624966aecc&page=2',
      expect.objectContaining({ cache: 'no-store', signal }),
    );
  });

  it('requests an uncached report and preserves the server error', async () => {
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(Response.json(report))
      .mockResolvedValueOnce(
        Response.json({ error: 'Usage scan unavailable' }, { status: 503 }),
      );
    vi.stubGlobal('fetch', fetch);
    const controller = new AbortController();

    await expect(
      fetchRepositoryUsage('repo ID', controller.signal),
    ).resolves.toEqual(report);
    expect(fetch).toHaveBeenCalledWith(
      '/api/v1/repos/repo%20ID/usage',
      expect.objectContaining({
        credentials: 'same-origin',
        cache: 'no-store',
        signal: controller.signal,
      }),
    );
    await expect(
      fetchRepositoryUsage('repo ID', controller.signal),
    ).rejects.toThrow('Usage scan unavailable');
    expect(fetch).toHaveBeenCalledTimes(2);
  });
});
