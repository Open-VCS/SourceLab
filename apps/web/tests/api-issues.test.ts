import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  issueResponseSchema,
  userIssuesResponseSchema,
  fetchUserIssues,
  fetchRepositoryIssues,
} from '../src/lib/api/issues';

const validIssue: Record<string, unknown> = {
  id: '550e8400-e29b-41d4-a716-446655440000',
  repository_id: '550e8400-e29b-41d4-a716-446655440001',
  title: 'Test Issue',
  body: 'Issue body text',
  state: 'open',
  author_id: '550e8400-e29b-41d4-a716-446655440002',
  created_at: '2026-07-27T10:00:00Z',
  updated_at: '2026-07-27T12:00:00Z',
};

describe('issueResponseSchema', () => {
  it('parses a valid issue payload', () => {
    const result = issueResponseSchema.parse(validIssue);
    expect(result.id).toBe('550e8400-e29b-41d4-a716-446655440000');
    expect(result.title).toBe('Test Issue');
    expect(result.state).toBe('open');
    expect(result.body).toBe('Issue body text');
  });

  it('rejects payload with missing id', () => {
    const { id: _id, ...payload } = validIssue;
    expect(() => issueResponseSchema.parse(payload)).toThrow();
  });

  it('rejects payload with invalid id (non-uuid)', () => {
    expect(() =>
      issueResponseSchema.parse({ ...validIssue, id: 'not-a-uuid' }),
    ).toThrow();
  });

  it('rejects payload with empty title', () => {
    expect(() =>
      issueResponseSchema.parse({ ...validIssue, title: '' }),
    ).toThrow();
  });

  it('rejects payload with missing title', () => {
    const { title: _title, ...payload } = validIssue;
    expect(() => issueResponseSchema.parse(payload)).toThrow();
  });

  it('rejects payload with empty state', () => {
    expect(() =>
      issueResponseSchema.parse({ ...validIssue, state: '' }),
    ).toThrow();
  });

  it('rejects payload with invalid repository_id (non-uuid)', () => {
    expect(() =>
      issueResponseSchema.parse({ ...validIssue, repository_id: 123 }),
    ).toThrow();
  });
});

describe('userIssuesResponseSchema', () => {
  it('parses an array of valid issues', () => {
    const payload = [validIssue, { ...validIssue, id: '550e8400-e29b-41d4-a716-446655440003' }];
    const result = userIssuesResponseSchema.parse(payload);
    expect(result).toHaveLength(2);
    expect(result[0]!.id).toBe('550e8400-e29b-41d4-a716-446655440000');
    expect(result[1]!.id).toBe('550e8400-e29b-41d4-a716-446655440003');
  });

  it('rejects array with invalid issue items', () => {
    const payload = [validIssue, { id: 'bad' }];
    expect(() => userIssuesResponseSchema.parse(payload)).toThrow();
  });

  it('rejects non-array payload', () => {
    expect(() => userIssuesResponseSchema.parse(validIssue)).toThrow();
  });

  it('parses empty array', () => {
    const result = userIssuesResponseSchema.parse([]);
    expect(result).toEqual([]);
  });
});

describe('fetchUserIssues', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('fetches user issues and returns parsed response', async () => {
    const issues = [
      validIssue,
      { ...validIssue, id: '550e8400-e29b-41d4-a716-446655440003', title: 'Second Issue' },
    ];
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(new Response(JSON.stringify(issues), { status: 200 })),
      ),
    );

    const result = await fetchUserIssues();
    expect(result).toHaveLength(2);
    expect(result[0]!.title).toBe('Test Issue');
    expect(result[1]!.title).toBe('Second Issue');
  });

  it('calls /api/v1/user/issues', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(new Response(JSON.stringify([]), { status: 200 })),
    );
    vi.stubGlobal('fetch', fetchMock);

    await fetchUserIssues();
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/user/issues',
      expect.objectContaining({ credentials: 'same-origin' }),
    );
  });

  it('throws with server error message on non-ok response', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'Unauthorized' }), { status: 401 }),
        ),
      ),
    );

    await expect(fetchUserIssues()).rejects.toThrow('Unauthorized');
  });

  it('throws with status fallback when error body is missing', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(null, { status: 500 }))),
    );

    await expect(fetchUserIssues()).rejects.toThrow('Issue API returned 500');
  });

  it('throws when server returns 204 (undefined parse)', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(null, { status: 204 }))),
    );

    await expect(fetchUserIssues()).rejects.toThrow();
  });

  it('rejects on network failure', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.reject(new Error('Network error'))),
    );

    await expect(fetchUserIssues()).rejects.toThrow('Network error');
  });

  it('rejects with server error when error body is malformed JSON', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(new Response('not json', { status: 400 })),
      ),
    );

    await expect(fetchUserIssues()).rejects.toThrow('Issue API returned 400');
  });
});

describe('fetchRepositoryIssues', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('fetches a repository issue page and validates its shape', async () => {
    const page = {
      items: [validIssue],
      total: 1,
      page: 1,
      per_page: 30,
      total_pages: 1,
    };
    const fetchMock = vi.fn(() =>
      Promise.resolve(new Response(JSON.stringify(page), { status: 200 })),
    );
    vi.stubGlobal('fetch', fetchMock);

    const result = await fetchRepositoryIssues(
      '550e8400-e29b-41d4-a716-446655440001',
    );

    expect(result.total).toBe(1);
    expect(result.items[0]!.title).toBe('Test Issue');
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/repos/550e8400-e29b-41d4-a716-446655440001/issues?per_page=100',
      expect.objectContaining({ credentials: 'same-origin' }),
    );
  });

  it('adds the state filter when one is selected', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({
            items: [],
            total: 0,
            page: 1,
            per_page: 30,
            total_pages: 0,
          }),
          { status: 200 },
        ),
      ),
    );
    vi.stubGlobal('fetch', fetchMock);

    await fetchRepositoryIssues('repo-id', 'open');

    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/repos/repo-id/issues?per_page=100&state=open',
      expect.objectContaining({ credentials: 'same-origin' }),
    );
  });
});
