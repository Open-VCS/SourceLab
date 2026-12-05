import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  repositoryResponseSchema,
  userReposResponseSchema,
  fetchUserRepos,
  fetchRepository,
  fetchRepositoryByOwnerAndSlug,
} from '../src/lib/api/repos';

const validRepository = {
  id: '550e8400-e29b-41d4-a716-446655440000',
  project_id: '550e8400-e29b-41d4-a716-446655440001',
  owner: 'testuser',
  slug: 'test-repo',
  description: '',
  visibility: 'public',
  archived: false,
  issues_enabled: true,
  pulls_enabled: true,
  provisioning_state: 'provisioned',
  lore_remote_name: 'origin',
  created_at: '2026-01-15T10:30:00Z',
  lore_remote_url: 'https://lore.example.com/testuser/test-repo',
};

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('repositoryResponseSchema', () => {
  it('parses a valid repository payload', () => {
    const payload: unknown = validRepository;
    const result = repositoryResponseSchema.parse(payload);
    expect(result).toEqual(validRepository);
  });

  it('parses payload with nullable lore_remote_url', () => {
    const payload: unknown = { ...validRepository, lore_remote_url: null };
    const result = repositoryResponseSchema.parse(payload);
    expect(result.lore_remote_url).toBeNull();
  });

  it('rejects payload with missing id', () => {
    const payload: unknown = {
      project_id: '550e8400-e29b-41d4-a716-446655440001',
      owner: 'testuser',
      slug: 'test-repo',
      visibility: 'public',
      provisioning_state: 'provisioned',
      lore_remote_name: 'origin',
      created_at: '2026-01-15T10:30:00Z',
      lore_remote_url: null,
    };
    expect(() => repositoryResponseSchema.parse(payload)).toThrow();
  });

  it('rejects payload with non-uuid id', () => {
    const payload: unknown = { ...validRepository, id: 'not-a-uuid' };
    expect(() => repositoryResponseSchema.parse(payload)).toThrow();
  });

  it('rejects payload with missing project_id', () => {
    const payload: unknown = {
      id: '550e8400-e29b-41d4-a716-446655440000',
      owner: 'testuser',
      slug: 'test-repo',
      visibility: 'public',
      provisioning_state: 'provisioned',
      lore_remote_name: 'origin',
      created_at: '2026-01-15T10:30:00Z',
      lore_remote_url: null,
    };
    expect(() => repositoryResponseSchema.parse(payload)).toThrow();
  });

  it('rejects payload with non-uuid project_id', () => {
    const payload: unknown = { ...validRepository, project_id: 'bad' };
    expect(() => repositoryResponseSchema.parse(payload)).toThrow();
  });

  it('rejects payload with empty owner', () => {
    const payload: unknown = { ...validRepository, owner: '' };
    expect(() => repositoryResponseSchema.parse(payload)).toThrow();
  });

  it('rejects payload with empty slug', () => {
    const payload: unknown = { ...validRepository, slug: '' };
    expect(() => repositoryResponseSchema.parse(payload)).toThrow();
  });

  it('rejects payload with empty visibility', () => {
    const payload: unknown = { ...validRepository, visibility: '' };
    expect(() => repositoryResponseSchema.parse(payload)).toThrow();
  });

  it('rejects payload with empty provisioning_state', () => {
    const payload: unknown = { ...validRepository, provisioning_state: '' };
    expect(() => repositoryResponseSchema.parse(payload)).toThrow();
  });

  it('rejects payload with empty lore_remote_name', () => {
    const payload: unknown = { ...validRepository, lore_remote_name: '' };
    expect(() => repositoryResponseSchema.parse(payload)).toThrow();
  });

  it('rejects payload with missing created_at', () => {
    const payload: unknown = {
      id: '550e8400-e29b-41d4-a716-446655440000',
      project_id: '550e8400-e29b-41d4-a716-446655440001',
      owner: 'testuser',
      slug: 'test-repo',
      visibility: 'public',
      provisioning_state: 'provisioned',
      lore_remote_name: 'origin',
      lore_remote_url: null,
    };
    expect(() => repositoryResponseSchema.parse(payload)).toThrow();
  });

  it('rejects payload with wrong type for owner', () => {
    const payload: unknown = { ...validRepository, owner: 42 };
    expect(() => repositoryResponseSchema.parse(payload)).toThrow();
  });
});

describe('userReposResponseSchema', () => {
  it('parses an array of valid repositories', () => {
    const payload: unknown = [validRepository];
    const result = userReposResponseSchema.parse(payload);
    expect(result).toEqual([validRepository]);
  });

  it('parses an empty array', () => {
    const payload: unknown = [];
    const result = userReposResponseSchema.parse(payload);
    expect(result).toEqual([]);
  });

  it('rejects payload with an invalid item', () => {
    const payload: unknown = [{ ...validRepository, id: 'bad' }];
    expect(() => userReposResponseSchema.parse(payload)).toThrow();
  });
});

describe('fetchUserRepos', () => {
  it('returns an array of repositories on success', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify([validRepository]), { status: 200 }),
      ),
    );
    vi.stubGlobal('fetch', fetchMock);

    const result = await fetchUserRepos();
    expect(result).toEqual([validRepository]);
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/user/repos',
      expect.objectContaining({ credentials: 'same-origin' }),
    );
  });

  it('throws on error response', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'Failed to fetch repos' }), {
            status: 500,
          }),
        ),
      ),
    );

    await expect(fetchUserRepos()).rejects.toThrow('Failed to fetch repos');
  });

  it('throws with status fallback when error body is not JSON', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(null, { status: 500 }))),
    );

    await expect(fetchUserRepos()).rejects.toThrow(
      'Repository API returned 500',
    );
  });
});

describe('fetchRepository', () => {
  it('returns a single repository on success', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify(validRepository), { status: 200 }),
      ),
    );
    vi.stubGlobal('fetch', fetchMock);

    const id = '550e8400-e29b-41d4-a716-446655440000';
    const result = await fetchRepository(id);
    expect(result).toEqual(validRepository);
    expect(fetchMock).toHaveBeenCalledWith(
      `/api/v1/repos/${id}`,
      expect.objectContaining({ credentials: 'same-origin' }),
    );
  });

  it('throws on error response', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'Repository not found' }), {
            status: 404,
          }),
        ),
      ),
    );

    await expect(fetchRepository('some-id')).rejects.toThrow(
      'Repository not found',
    );
  });
});

describe('fetchRepositoryByOwnerAndSlug', () => {
  it('returns a single repository on success', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify(validRepository), { status: 200 }),
      ),
    );
    vi.stubGlobal('fetch', fetchMock);

    const result = await fetchRepositoryByOwnerAndSlug(
      'testuser',
      'test-repo',
    );
    expect(result).toEqual(validRepository);
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/repos/by-path/testuser/test-repo',
      expect.objectContaining({ credentials: 'same-origin' }),
    );
  });

  it('throws on error response', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify({
              error: 'Repository not found by owner and slug',
            }),
            { status: 404 },
          ),
        ),
      ),
    );

    await expect(
      fetchRepositoryByOwnerAndSlug('testuser', 'test-repo'),
    ).rejects.toThrow('Repository not found by owner and slug');
  });
});
