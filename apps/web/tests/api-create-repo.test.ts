import { afterEach, describe, expect, it, vi } from 'vitest';

import { createRepository } from '../src/lib/api/create-repo';
import { repositoryResponseSchema } from '../src/lib/api/repos';

const projectId = '22222222-2222-4222-8222-222222222222';
const repositoryId = '11111111-1111-4111-8111-111111111111';
const validPayload = {
  id: repositoryId,
  project_id: projectId,
  owner: 'testuser',
  slug: 'my-repo',
  visibility: 'private',
  provisioning_state: 'active',
  lore_remote_name: 'my-repo',
  lore_remote_url: null,
  created_at: '2026-07-23T12:00:00Z',
};

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe('repositoryResponseSchema', () => {
  it('parses a valid repository response', () => {
    const result = repositoryResponseSchema.parse(validPayload);
    expect(result).toEqual(validPayload);
  });

  it('rejects payload with non-uuid id', () => {
    expect(() =>
      repositoryResponseSchema.parse({ ...validPayload, id: 'not-a-uuid' }),
    ).toThrow();
  });

  it('rejects payload with invalid provisioning_state type', () => {
    expect(() =>
      repositoryResponseSchema.parse({ ...validPayload, provisioning_state: 42 }),
    ).toThrow();
  });

  it('rejects empty payload', () => {
    expect(() => repositoryResponseSchema.parse({})).toThrow();
  });
});

describe('createRepository API', () => {
  it('returns a parsed RepositoryResponse on success', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(new Response(JSON.stringify(validPayload), { status: 200 })),
      ),
    );

    const result = await createRepository(projectId, 'my-repo', 'private');
    expect(result).toEqual(validPayload);
  });

  it('throws the server error message from the error envelope', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'slug exists' }), { status: 409 }),
        ),
      ),
    );

    await expect(createRepository(projectId, 'my-repo', 'private')).rejects.toThrow(
      'slug exists',
    );
  });

  it('throws a status-based fallback when error response has no body', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(null, { status: 500 }))),
    );

    await expect(createRepository(projectId, 'my-repo', 'private')).rejects.toThrow(
      'Repository API returned 500',
    );
  });
});

describe('createRepository CSRF', () => {
  it('sends X-CSRF-Token header when sourcelab_csrf cookie exists', async () => {
    vi.spyOn(document, 'cookie', 'get').mockReturnValue(
      'sourcelab_csrf=test-csrf-token-value',
    );

    const fetchMock = vi.fn(() =>
      Promise.resolve(new Response(JSON.stringify(validPayload), { status: 200 })),
    );
    vi.stubGlobal('fetch', fetchMock);

    await createRepository(projectId, 'my-repo', 'private');

    expect(fetchMock).toHaveBeenCalledWith(
      expect.stringContaining(`/api/v1/projects/${projectId}/repos`),
      expect.objectContaining({
        headers: expect.objectContaining({
          'X-CSRF-Token': 'test-csrf-token-value',
        }),
      }),
    );
  });

  it('does not send X-CSRF-Token header when no CSRF cookie exists', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(new Response(JSON.stringify(validPayload), { status: 200 })),
    );
    vi.stubGlobal('fetch', fetchMock);

    await createRepository(projectId, 'my-repo', 'private');

    expect(fetchMock).toHaveBeenCalledWith(
      expect.stringContaining('/api/v1/projects/'),
      expect.not.objectContaining({
        headers: expect.objectContaining({
          'X-CSRF-Token': expect.any(String),
        }),
      }),
    );
  });
});
