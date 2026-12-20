import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  closeRepositoryIssue,
  commentPageSchema,
  commentResponseSchema,
  createIssueComment,
  createIssueInputSchema,
  createRepositoryIssue,
  deleteIssueComment,
  deleteRepositoryIssue,
  getIssueComment,
  getRepositoryIssue,
  issueResponseSchema,
  issuePageSchema,
  listIssueComments,
  listRepositoryIssues,
  reopenRepositoryIssue,
  updateIssueComment,
  updateIssueInputSchema,
  updateRepositoryIssue,
  userIssuesResponseSchema,
  fetchUserIssues,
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

  it('defaults missing relation fields for older payloads', () => {
    const parsed = issueResponseSchema.parse(validIssue);
    expect(parsed.labels).toEqual([]);
    expect(parsed.assignees).toEqual([]);
    expect(parsed.milestone).toBeNull();
    expect(parsed.comments_count).toBe(0);
  });

  it('parses embedded labels, assignees, and milestone summaries', () => {
    const parsed = issueResponseSchema.parse({
      ...validIssue,
      labels: [
        { id: '550e8400-e29b-41d4-a716-446655440010', name: 'bug', color: '#d73a4a' },
      ],
      assignees: [
        { id: '550e8400-e29b-41d4-a716-446655440011', username: 'alice' },
      ],
      milestone: {
        id: '550e8400-e29b-41d4-a716-446655440012',
        title: 'v1.0',
        state: 'open',
      },
    });
    expect(parsed.labels[0]?.name).toBe('bug');
    expect(parsed.assignees[0]?.username).toBe('alice');
    expect(parsed.milestone?.title).toBe('v1.0');
  });
});

describe('userIssuesResponseSchema', () => {
  it('parses an array of valid issues', () => {
    const payload = [
      validIssue,
      { ...validIssue, id: '550e8400-e29b-41d4-a716-446655440003' },
    ];
    const result = userIssuesResponseSchema.parse(payload);
    expect(result).toHaveLength(2);
    const [first, second] = result;
    if (!first || !second) throw new Error('expected two parsed issues');
    expect(first.id).toBe('550e8400-e29b-41d4-a716-446655440000');
    expect(second.id).toBe('550e8400-e29b-41d4-a716-446655440003');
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
      {
        ...validIssue,
        id: '550e8400-e29b-41d4-a716-446655440003',
        title: 'Second Issue',
      },
    ];
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(new Response(JSON.stringify(issues), { status: 200 })),
      ),
    );

    const result = await fetchUserIssues();
    expect(result).toHaveLength(2);
    const [first, second] = result;
    if (!first || !second) throw new Error('expected two fetched issues');
    expect(first.title).toBe('Test Issue');
    expect(second.title).toBe('Second Issue');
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
          new Response(JSON.stringify({ error: 'Unauthorized' }), {
            status: 401,
          }),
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
      vi.fn(() => Promise.resolve(new Response('not json', { status: 400 }))),
    );

    await expect(fetchUserIssues()).rejects.toThrow('Issue API returned 400');
  });
});

const validComment: Record<string, unknown> = {
  id: '550e8400-e29b-41d4-a716-446655440010',
  issue_id: '550e8400-e29b-41d4-a716-446655440000',
  body: 'A comment',
  created_at: '2026-07-27T11:00:00Z',
};

const issuePage = {
  items: [validIssue],
  total: 1,
  page: 1,
  per_page: 20,
  total_pages: 1,
};

const commentPage = {
  items: [validComment],
  total: 1,
  page: 1,
  per_page: 20,
  total_pages: 1,
};

const stubFetch = (
  payload: unknown,
  status = 200,
): ReturnType<typeof vi.fn> => {
  const fetchMock = vi.fn(() =>
    Promise.resolve(new Response(JSON.stringify(payload), { status })),
  );
  vi.stubGlobal('fetch', fetchMock);
  return fetchMock;
};

afterEach(() => {
  document.cookie = 'sourcelab_csrf=; Max-Age=0; path=/';
});

describe('issuePageSchema', () => {
  it('parses a valid issue page', () => {
    const parsed = issuePageSchema.parse(issuePage);
    expect(parsed.items).toHaveLength(1);
    expect(parsed.total_pages).toBe(1);
  });

  it('rejects a page with invalid items', () => {
    expect(() =>
      issuePageSchema.parse({ ...issuePage, items: [{ id: 'bad' }] }),
    ).toThrow();
  });

  it('rejects negative totals', () => {
    expect(() => issuePageSchema.parse({ ...issuePage, total: -1 })).toThrow();
  });
});

describe('comment schemas', () => {
  it('parses a valid comment', () => {
    const parsed = commentResponseSchema.parse(validComment);
    expect(parsed.body).toBe('A comment');
    expect(parsed.author_username).toBeUndefined();
  });

  it('keeps the public comment author when supplied', () => {
    const parsed = commentResponseSchema.parse({ ...validComment, author_username: 'river' });
    expect(parsed.author_username).toBe('river');
  });

  it('rejects a comment with a non-uuid issue_id', () => {
    expect(() =>
      commentResponseSchema.parse({ ...validComment, issue_id: 'nope' }),
    ).toThrow();
  });

  it('parses a valid comment page', () => {
    const parsed = commentPageSchema.parse(commentPage);
    expect(parsed.items[0]?.id).toBe(validComment.id);
  });
});

describe('input schemas', () => {
  it('accepts a valid create issue input', () => {
    expect(createIssueInputSchema.parse({ title: 'Title', body: '' })).toEqual({
      title: 'Title',
      body: '',
    });
  });

  it('accepts optional create relations', () => {
    const parsed = createIssueInputSchema.parse({
      title: 'Title',
      body: '',
      label_ids: ['550e8400-e29b-41d4-a716-446655440010'],
      milestone_id: null,
      assignee_ids: ['550e8400-e29b-41d4-a716-446655440011'],
    });
    expect(parsed.label_ids).toHaveLength(1);
    expect(parsed.milestone_id).toBeNull();
  });

  it('rejects non-uuid create relations', () => {
    expect(() =>
      createIssueInputSchema.parse({
        title: 'Title',
        body: '',
        label_ids: ['bug'],
      }),
    ).toThrow();
  });

  it('rejects an empty or overlong issue title', () => {
    expect(() =>
      createIssueInputSchema.parse({ title: '', body: '' }),
    ).toThrow();
    expect(() =>
      createIssueInputSchema.parse({ title: 'x'.repeat(256), body: '' }),
    ).toThrow();
  });

  it('requires an issue state when updating', () => {
    expect(() =>
      updateIssueInputSchema.parse({ title: 'Title', body: '' }),
    ).toThrow();
    expect(
      updateIssueInputSchema.parse({
        title: 'Title',
        body: '',
        state: 'closed',
      }).state,
    ).toBe('closed');
  });
});

describe('repository issue client', () => {
  const repositoryId = '550e8400-e29b-41d4-a716-446655440001';
  const issueId = '550e8400-e29b-41d4-a716-446655440000';

  it('lists issues with state and pagination query parameters', async () => {
    const fetchMock = stubFetch(issuePage);

    await listRepositoryIssues(repositoryId, {
      state: 'open',
      page: 2,
      perPage: 10,
    });

    expect(fetchMock).toHaveBeenCalledWith(
      `/api/v1/repos/${repositoryId}/issues?state=open&page=2&per_page=10`,
      expect.objectContaining({ credentials: 'same-origin' }),
    );
  });

  it('serialises search, label, milestone, assignee, sort, and order filters', async () => {
    const fetchMock = stubFetch(issuePage);
    const labelId = '550e8400-e29b-41d4-a716-446655440020';
    const milestoneId = '550e8400-e29b-41d4-a716-446655440021';
    const assigneeId = '550e8400-e29b-41d4-a716-446655440022';

    await listRepositoryIssues(repositoryId, {
      state: 'closed',
      q: 'login bug',
      labels: [labelId],
      milestone: milestoneId,
      assignee: assigneeId,
      sort: 'title',
      order: 'asc',
    });

    expect(fetchMock).toHaveBeenCalledWith(
      `/api/v1/repos/${repositoryId}/issues?state=closed&q=login+bug&labels=${labelId}&milestone=${milestoneId}&assignee=${assigneeId}&sort=title&order=asc`,
      expect.objectContaining({ credentials: 'same-origin' }),
    );
  });

  it('serialises none milestone and assignee filters', async () => {
    const fetchMock = stubFetch(issuePage);

    await listRepositoryIssues(repositoryId, {
      milestone: 'none',
      assignee: 'none',
    });

    expect(fetchMock).toHaveBeenCalledWith(
      `/api/v1/repos/${repositoryId}/issues?milestone=none&assignee=none`,
      expect.objectContaining({ credentials: 'same-origin' }),
    );
  });

  it('gets one issue by repository and issue id', async () => {
    const fetchMock = stubFetch(validIssue);

    const result = await getRepositoryIssue(repositoryId, issueId);

    expect(result.title).toBe('Test Issue');
    expect(fetchMock).toHaveBeenCalledWith(
      `/api/v1/repos/${repositoryId}/issues/${issueId}`,
      expect.any(Object),
    );
  });

  it('creates an issue with the CSRF header', async () => {
    document.cookie = 'sourcelab_csrf=csrf-token';
    const fetchMock = stubFetch(validIssue, 201);

    await createRepositoryIssue(repositoryId, {
      title: 'Test Issue',
      body: 'Issue body text',
    });

    expect(fetchMock).toHaveBeenCalledWith(
      `/api/v1/repos/${repositoryId}/issues`,
      expect.objectContaining({
        method: 'POST',
        body: JSON.stringify({ title: 'Test Issue', body: 'Issue body text' }),
        headers: expect.objectContaining({ 'X-CSRF-Token': 'csrf-token' }),
        credentials: 'same-origin',
      }),
    );
  });

  it('updates an issue with a PATCH body', async () => {
    const fetchMock = stubFetch({ ...validIssue, state: 'closed' });

    await updateRepositoryIssue(repositoryId, issueId, {
      title: 'Test Issue',
      body: 'Issue body text',
      state: 'closed',
    });

    expect(fetchMock).toHaveBeenCalledWith(
      `/api/v1/repos/${repositoryId}/issues/${issueId}`,
      expect.objectContaining({
        method: 'PATCH',
        body: JSON.stringify({
          title: 'Test Issue',
          body: 'Issue body text',
          state: 'closed',
        }),
      }),
    );
  });

  it('closes an issue through the close endpoint', async () => {
    const fetchMock = stubFetch({ ...validIssue, state: 'closed' });

    const result = await closeRepositoryIssue(repositoryId, issueId);

    expect(result.state).toBe('closed');
    expect(fetchMock).toHaveBeenCalledWith(
      `/api/v1/repos/${repositoryId}/issues/${issueId}/close`,
      expect.objectContaining({ method: 'POST' }),
    );
  });

  it('reopens an issue through the reopen endpoint', async () => {
    document.cookie = 'sourcelab_csrf=csrf-token';
    const fetchMock = stubFetch({ ...validIssue, state: 'open' });

    const result = await reopenRepositoryIssue(repositoryId, issueId);

    expect(result.state).toBe('open');
    expect(fetchMock).toHaveBeenCalledWith(
      `/api/v1/repos/${repositoryId}/issues/${issueId}/reopen`,
      expect.objectContaining({
        method: 'POST',
        headers: expect.objectContaining({ 'X-CSRF-Token': 'csrf-token' }),
      }),
    );
  });

  it('deletes an issue and accepts 204', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(new Response(null, { status: 204 })),
    );
    vi.stubGlobal('fetch', fetchMock);

    await expect(
      deleteRepositoryIssue(repositoryId, issueId),
    ).resolves.toBeUndefined();
    expect(fetchMock).toHaveBeenCalledWith(
      `/api/v1/repos/${repositoryId}/issues/${issueId}`,
      expect.objectContaining({ method: 'DELETE' }),
    );
  });

  it('throws the Issue API fallback for an unusable error body', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(null, { status: 500 }))),
    );

    await expect(getRepositoryIssue(repositoryId, issueId)).rejects.toThrow(
      'Issue API returned 500',
    );
  });
});

describe('comment client', () => {
  const issueId = '550e8400-e29b-41d4-a716-446655440000';
  const commentId = '550e8400-e29b-41d4-a716-446655440010';

  it('lists comments with pagination', async () => {
    const fetchMock = stubFetch(commentPage);

    const result = await listIssueComments(issueId, { page: 2, perPage: 5 });

    expect(result.items).toHaveLength(1);
    expect(fetchMock).toHaveBeenCalledWith(
      `/api/v1/issues/${issueId}/comments?page=2&per_page=5`,
      expect.any(Object),
    );
  });

  it('creates a comment', async () => {
    document.cookie = 'sourcelab_csrf=csrf-token';
    const fetchMock = stubFetch(validComment, 201);

    await createIssueComment(issueId, { body: 'A comment' });

    expect(fetchMock).toHaveBeenCalledWith(
      `/api/v1/issues/${issueId}/comments`,
      expect.objectContaining({
        method: 'POST',
        body: JSON.stringify({ body: 'A comment' }),
        headers: expect.objectContaining({ 'X-CSRF-Token': 'csrf-token' }),
      }),
    );
  });

  it('gets a comment by id', async () => {
    const fetchMock = stubFetch(validComment);

    const result = await getIssueComment(commentId);

    expect(result.id).toBe(commentId);
    expect(fetchMock).toHaveBeenCalledWith(
      `/api/v1/comments/${commentId}`,
      expect.any(Object),
    );
  });

  it('updates a comment', async () => {
    const fetchMock = stubFetch({ ...validComment, body: 'Edited' });

    await updateIssueComment(commentId, { body: 'Edited' });

    expect(fetchMock).toHaveBeenCalledWith(
      `/api/v1/comments/${commentId}`,
      expect.objectContaining({
        method: 'PATCH',
        body: JSON.stringify({ body: 'Edited' }),
      }),
    );
  });

  it('deletes a comment and accepts 204', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(new Response(null, { status: 204 })),
    );
    vi.stubGlobal('fetch', fetchMock);

    await expect(deleteIssueComment(commentId)).resolves.toBeUndefined();
    expect(fetchMock).toHaveBeenCalledWith(
      `/api/v1/comments/${commentId}`,
      expect.objectContaining({ method: 'DELETE' }),
    );
  });

  it('rejects an empty comment before calling fetch', async () => {
    const fetchMock = stubFetch(validComment, 201);

    await expect(createIssueComment(issueId, { body: '' })).rejects.toThrow();
    expect(fetchMock).not.toHaveBeenCalled();
  });
});
