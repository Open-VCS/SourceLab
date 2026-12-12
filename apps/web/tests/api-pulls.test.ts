import { describe, expect, it, vi, afterEach } from 'vitest';
import {
  pullRequestResponseSchema,
  userPullsResponseSchema,
  fetchUserPulls,
} from '../src/lib/api/pulls';

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

const validPull = {
  id: '550e8400-e29b-41d4-a716-446655440000',
  repository_id: '550e8400-e29b-41d4-a716-446655440001',
  title: 'Fix login bug',
  description: 'A detailed description',
  state: 'open',
  author_id: '550e8400-e29b-41d4-a716-446655440002',
  source_branch: 'fix/login',
  target_branch: 'main',
  created_at: '2026-07-01T12:00:00Z',
  updated_at: '2026-07-02T12:00:00Z',
};

const validResponse = [validPull];

describe('pullRequestResponseSchema', () => {
  it('parses a valid pull request payload', () => {
    const result = pullRequestResponseSchema.parse(validPull);
    expect(result.title).toBe('Fix login bug');
    expect(result.state).toBe('open');
  });

  it('rejects payload with missing title', () => {
    const { title: _title, ...payload } = validPull;
    expect(() => pullRequestResponseSchema.parse(payload)).toThrow();
  });

  it('rejects payload with empty title', () => {
    expect(() =>
      pullRequestResponseSchema.parse({ ...validPull, title: '' }),
    ).toThrow();
  });

  it('rejects payload with non-uuid id', () => {
    expect(() =>
      pullRequestResponseSchema.parse({ ...validPull, id: 'not-a-uuid' }),
    ).toThrow();
  });

  it('rejects payload with missing required fields', () => {
    expect(() => pullRequestResponseSchema.parse({})).toThrow();
  });
});

describe('userPullsResponseSchema', () => {
  it('parses an array of valid pull requests', () => {
    const payload = [
      validPull,
      { ...validPull, id: '550e8400-e29b-41d4-a716-446655440003' },
    ];
    const result = userPullsResponseSchema.parse(payload);
    expect(result).toHaveLength(2);
    expect(result[0]?.title).toBe('Fix login bug');
  });

  it('rejects an array with an invalid pull request', () => {
    const payload = [validPull, { ...validPull, title: '' }];
    expect(() => userPullsResponseSchema.parse(payload)).toThrow();
  });

  it('rejects non-array payload', () => {
    expect(() => userPullsResponseSchema.parse(validPull)).toThrow();
  });
});

describe('fetchUserPulls', () => {
  it('fetches and returns parsed pull requests', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify(validResponse), { status: 200 }),
        ),
      ),
    );

    const result = await fetchUserPulls();
    expect(result).toHaveLength(1);
    expect(result[0]?.title).toBe('Fix login bug');
    expect(fetch).toHaveBeenCalledWith(
      '/api/v1/user/pulls',
      expect.objectContaining({ credentials: 'same-origin' }),
    );
  });

  it('throws server error message on non-ok response with error envelope', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'Unauthorized' }), {
            status: 401,
          }),
        ),
      ),
    );

    await expect(fetchUserPulls()).rejects.toThrow('Unauthorized');
  });


  it('signals required web acceptance only on the server policy header', async () => {
    const policyRequired = vi.fn();
    window.addEventListener('versionlab:web-policy-required', policyRequired);
    try {
      const forbidden = { error: 'Access denied' };
      const fetchMock = vi.fn()
        .mockResolvedValueOnce(new Response(JSON.stringify(forbidden), { status: 403 }))
        .mockResolvedValueOnce(new Response(JSON.stringify(forbidden), {
          status: 403,
          headers: { 'X-VersionLab-Web-Policy': 'required' },
        }));
      vi.stubGlobal('fetch', fetchMock);
      await expect(fetchUserPulls()).rejects.toThrow('Access denied');
      expect(policyRequired).not.toHaveBeenCalled();
      await expect(fetchUserPulls()).rejects.toThrow('Access denied');
      expect(policyRequired).toHaveBeenCalledTimes(1);
    } finally {
      window.removeEventListener('versionlab:web-policy-required', policyRequired);
    }
  });

  it('throws fallback message on non-ok response without error body', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(null, { status: 500 }))),
    );

    await expect(fetchUserPulls()).rejects.toThrow(
      'Pull request API returned 500',
    );
  });

  it('throws when response is 204 (undefined cannot be parsed as array)', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(null, { status: 204 }))),
    );

    await expect(fetchUserPulls()).rejects.toThrow();
  });

  it('throws on network failure', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.reject(new Error('Network failure'))),
    );

    await expect(fetchUserPulls()).rejects.toThrow('Network failure');
  });

  it('throws on malformed JSON response', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('not json', { status: 200 }))),
    );

    await expect(fetchUserPulls()).rejects.toThrow();
  });
});
