import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  fetchRepositorySearch,
  repositorySearchLimitSchema,
  repositorySearchOffsetSchema,
  repositorySearchQuerySchema,
  repositorySearchResponseSchema,
} from '../src/lib/api/search';

const validRepository = {
  id: '550e8400-e29b-41d4-a716-446655440000',
  project_id: '550e8400-e29b-41d4-a716-446655440001',
  owner: 'testuser',
  slug: 'test-repo',
  description: 'A test repository',
  visibility: 'public',
  archived: false,
  issues_enabled: true,
  pulls_enabled: true,
  provisioning_state: 'active',
  lore_remote_name: 'testuser/test-repo',
  created_at: '2026-01-15T10:30:00Z',
  lore_remote_url: null,
};

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('repository search schemas', () => {
  it('parses an array of repositories', () => {
    const payload: unknown = [validRepository];
    expect(repositorySearchResponseSchema.parse(payload)).toEqual([
      validRepository,
    ]);
  });

  it('parses an empty result set', () => {
    expect(repositorySearchResponseSchema.parse([])).toEqual([]);
  });

  it('rejects malformed repository payloads', () => {
    const payload: unknown = [{ ...validRepository, id: 'not-a-uuid' }];
    expect(() => repositorySearchResponseSchema.parse(payload)).toThrow();
  });

  it('trims and bounds the query', () => {
    expect(repositorySearchQuerySchema.parse('  api  ')).toBe('api');
    expect(() => repositorySearchQuerySchema.parse('   ')).toThrow();
    expect(() => repositorySearchQuerySchema.parse('a'.repeat(101))).toThrow();
  });

  it('bounds limit and offset', () => {
    expect(repositorySearchLimitSchema.parse(1)).toBe(1);
    expect(repositorySearchLimitSchema.parse(50)).toBe(50);
    expect(() => repositorySearchLimitSchema.parse(0)).toThrow();
    expect(() => repositorySearchLimitSchema.parse(51)).toThrow();
    expect(repositorySearchOffsetSchema.parse(0)).toBe(0);
    expect(() => repositorySearchOffsetSchema.parse(-1)).toThrow();
    expect(() => repositorySearchOffsetSchema.parse(501)).toThrow();
  });
});

describe('fetchRepositorySearch', () => {
  it('requests the search endpoint with an encoded query and pagination', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify([validRepository]), { status: 200 }),
      ),
    );
    vi.stubGlobal('fetch', fetchMock);

    const result = await fetchRepositorySearch({ q: '  api service ', limit: 5, offset: 10 });

    expect(result).toEqual([validRepository]);
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/search/repositories?q=api+service&limit=5&offset=10',
      expect.objectContaining({ credentials: 'same-origin' }),
    );
  });

  it('defaults the page size and offset', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(new Response(JSON.stringify([]), { status: 200 })),
    );
    vi.stubGlobal('fetch', fetchMock);

    await fetchRepositorySearch({ q: 'api' });

    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/search/repositories?q=api&limit=20&offset=0',
      expect.objectContaining({ credentials: 'same-origin' }),
    );
  });

  it('throws before fetching when the query is blank', async () => {
    const fetchMock = vi.fn();
    vi.stubGlobal('fetch', fetchMock);

    await expect(fetchRepositorySearch({ q: '   ' })).rejects.toThrow();
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('preserves the server error envelope', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'invalid limit' }), {
            status: 422,
          }),
        ),
      ),
    );

    await expect(fetchRepositorySearch({ q: 'api' })).rejects.toThrow(
      'invalid limit',
    );
  });
});
