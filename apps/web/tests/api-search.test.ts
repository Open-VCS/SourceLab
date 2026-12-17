import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  fetchRepositorySearch,
  fetchWorkSearch,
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

describe('fetchWorkSearch', () => {
  const id = '550e8400-e29b-41d4-a716-446655440000';
  const item = { id, href: `/testuser/test-repo/pulls/${id}`, repository: 'testuser/test-repo',
    state: 'open', draft: true, number: 7, title: 'Build queue bug' };
  const data = { items: [item], total: 21, page: 2, per_page: 20, total_pages: 2 };
  it('keeps query punctuation and uses the shared private, cancellable request path', async () => {
    const fetchMock = vi.fn(() => Promise.resolve(new Response(JSON.stringify(data), { status: 200 })));
    vi.stubGlobal('fetch', fetchMock);
    const signal = new AbortController().signal;
    await expect(fetchWorkSearch('pull', '  render & %_! ', 2, signal)).resolves.toEqual(data);
    expect(fetchMock).toHaveBeenCalledWith('/api/v1/search/work?kind=pull&q=render+%26+%25_%21&page=2',
      expect.objectContaining({ credentials: 'same-origin', cache: 'no-store', signal }));
  });

  it('rejects a broken result link rather than presenting it', async () => {
    vi.stubGlobal('fetch', vi.fn(() => Promise.resolve(new Response(JSON.stringify({
      ...data, items: [{ ...item, href: '//unrelated.example/path/pulls/result' }],
    }), { status: 200 }))));
    await expect(fetchWorkSearch('pull', 'render', 2)).rejects.toThrow();
  });
});
