import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  compareFileSchema,
  compareResponseSchema,
  fetchCompare,
  fetchPublicPullCompare,
} from '../src/lib/api/lore';

const repositoryId = '00000000-0000-4000-8000-000000000001';
const base = 'a'.repeat(64);
const head = 'b'.repeat(64);

const payload = {
  base,
  head,
  files: [
    {
      path: 'src/main.go',
      action: 'keep',
      patch: '--- src/main.go@1\n+++ src/main.go@2\n@@ -1 +1 @@\n-old\n+new\n',
      binary: false,
      additions: 1,
      deletions: 1,
    },
  ],
  files_changed: 1,
  additions: 1,
  deletions: 1,
};

afterEach(() => {
  vi.restoreAllMocks();
});

describe('compare schemas', () => {
  it('parses a compare response', () => {
    const result = compareResponseSchema.parse(payload);
    expect(result.files).toHaveLength(1);
    expect(result.files[0]?.action).toBe('keep');
  });

  it('rejects unknown file actions', () => {
    expect(() =>
      compareFileSchema.parse({ ...payload.files[0], action: 'merge' }),
    ).toThrow();
  });

  it('rejects negative counters', () => {
    expect(() =>
      compareResponseSchema.parse({ ...payload, additions: -1 }),
    ).toThrow();
  });
});

describe('fetchCompare', () => {
  it('requests the compare endpoint with both revisions', async () => {
    const fetchMock = vi
      .spyOn(globalThis, 'fetch')
      .mockResolvedValue(new Response(JSON.stringify(payload), { status: 200 }));

    const result = await fetchCompare(repositoryId, base, head);

    expect(result.files_changed).toBe(1);
    const requested = fetchMock.mock.calls[0]?.[0];
    expect(String(requested)).toContain(`/api/v1/repos/${repositoryId}/compare?base=${base}`);
    expect(String(requested)).toContain(`head=${head}`);
  });

  it('surfaces API errors', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(JSON.stringify({ error: 'invalid base revision' }), { status: 422 }),
    );

    await expect(fetchCompare(repositoryId, 'nope')).rejects.toThrow(
      'invalid base revision',
    );
  });
});

it('requests only the repository-scoped PR comparison for a guest, not arbitrary user-supplied refs', async () => {
  const call = vi.spyOn(globalThis, 'fetch').mockResolvedValue(Response.json({ ...payload, repository_id: repositoryId }));
  await expect(fetchPublicPullCompare(repositoryId, 'pull-1')).resolves.toMatchObject({ base, head });
  expect(call.mock.calls[0]?.[0]).toBe(`/api/v1/public/repositories/${repositoryId}/pulls/pull-1/compare`);
});
