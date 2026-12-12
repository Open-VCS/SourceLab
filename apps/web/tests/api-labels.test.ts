import { afterEach, describe, expect, it, vi } from 'vitest';

import {
  createLabelInputSchema,
  createRepositoryLabel,
  createRepositoryMilestone,
  deleteRepositoryLabel,
  deleteRepositoryMilestone,
  issueAssigneesResponseSchema,
  issueLabelsResponseSchema,
  issueMilestoneResponseSchema,
  labelSchema,
  listIssueAssignees,
  listIssueLabels,
  listRepositoryLabels,
  listRepositoryMilestones,
  milestoneSchema,
  replaceIssueAssignees,
  replaceIssueLabels,
  searchAssigneeCandidates,
  setIssueMilestone,
  updateRepositoryLabel,
  updateRepositoryMilestone,
} from '../src/lib/api/labels';

const repositoryId = '550e8400-e29b-41d4-a716-446655440000';
const labelId = '550e8400-e29b-41d4-a716-446655440001';
const milestoneId = '550e8400-e29b-41d4-a716-446655440002';
const issueId = '550e8400-e29b-41d4-a716-446655440003';
const userId = '550e8400-e29b-41d4-a716-446655440004';

const labelPayload = {
  id: labelId,
  repository_id: repositoryId,
  name: 'bug',
  color: '#d73a4a',
  description: 'Something is broken',
  created_at: '2026-08-01T10:00:00Z',
};

const milestonePayload = {
  id: milestoneId,
  repository_id: repositoryId,
  title: 'v1.0',
  description: 'First release',
  due_date: '2026-09-01T00:00:00Z',
  state: 'open',
  created_at: '2026-08-01T10:00:00Z',
  closed_at: null,
};

const js = (payload: unknown, status = 200): Response =>
  new Response(JSON.stringify(payload), { status });

afterEach(() => {
  vi.unstubAllGlobals();
  document.cookie = 'versionlab_csrf=; Max-Age=0; path=/';
});

describe('label and milestone schemas', () => {
  it('parses a label with a hex colour', () => {
    const parsed = labelSchema.parse(labelPayload);
    expect(parsed.name).toBe('bug');
    expect(parsed.color).toBe('#d73a4a');
  });

  it('rejects a label with an invalid colour', () => {
    expect(() =>
      labelSchema.parse({ ...labelPayload, color: 'red' }),
    ).toThrow();
  });

  it('rejects a label name over 64 characters', () => {
    expect(() =>
      labelSchema.parse({ ...labelPayload, name: 'a'.repeat(65) }),
    ).toThrow();
  });

  it('parses a milestone and rejects an unknown state', () => {
    expect(milestoneSchema.parse(milestonePayload).state).toBe('open');
    expect(() =>
      milestoneSchema.parse({ ...milestonePayload, state: 'pending' }),
    ).toThrow();
  });

  it('parses relation envelopes', () => {
    expect(issueLabelsResponseSchema.parse({ labels: [labelPayload] }).labels)
      .toHaveLength(1);
    expect(
      issueAssigneesResponseSchema.parse({
        assignees: [{ id: userId, username: 'alice' }],
      }).assignees[0]?.username,
    ).toBe('alice');
    expect(
      issueMilestoneResponseSchema.parse({ milestone: null }).milestone,
    ).toBeNull();
  });

  it('normalises optional create-label fields through the input schema', () => {
    const parsed = createLabelInputSchema.parse({
      name: '  bug  ',
      color: '#d73a4a',
    });
    expect(parsed.name).toBe('bug');
    expect(parsed.description).toBe('');
  });
});

describe('label transport', () => {
  it('lists repository labels', async () => {
    const fetchMock = vi.fn(() => Promise.resolve(js([labelPayload])));
    vi.stubGlobal('fetch', fetchMock);

    const labels = await listRepositoryLabels(repositoryId);
    expect(labels[0]?.name).toBe('bug');
    expect(fetchMock).toHaveBeenCalledWith(
      `/api/v1/repos/${repositoryId}/labels`,
      expect.objectContaining({ credentials: 'same-origin' }),
    );
  });

  it('creates a label with CSRF headers', async () => {
    document.cookie = 'versionlab_csrf=token-123; path=/';
    const fetchMock = vi.fn(() => Promise.resolve(js(labelPayload, 201)));
    vi.stubGlobal('fetch', fetchMock);

    const created = await createRepositoryLabel(repositoryId, {
      name: 'bug',
      color: '#d73a4a',
      description: 'Something is broken',
    });
    expect(created.id).toBe(labelId);
    expect(fetchMock).toHaveBeenCalledWith(
      `/api/v1/repos/${repositoryId}/labels`,
      expect.objectContaining({
        method: 'POST',
        headers: expect.objectContaining({ 'X-CSRF-Token': 'token-123' }),
      }),
    );
  });

  it('updates and deletes a label', async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(js({ ...labelPayload, name: 'defect' }))
      .mockResolvedValueOnce(new Response(null, { status: 204 }));
    vi.stubGlobal('fetch', fetchMock);

    const updated = await updateRepositoryLabel(repositoryId, labelId, {
      name: 'defect',
      color: '#d73a4a',
    });
    expect(updated.name).toBe('defect');
    await deleteRepositoryLabel(repositoryId, labelId);
    expect(fetchMock).toHaveBeenLastCalledWith(
      `/api/v1/repos/${repositoryId}/labels/${labelId}`,
      expect.objectContaining({ method: 'DELETE' }),
    );
  });

  it('rejects an invalid colour before sending', async () => {
    const fetchMock = vi.fn();
    vi.stubGlobal('fetch', fetchMock);
    await expect(
      createRepositoryLabel(repositoryId, { name: 'bug', color: 'red' }),
    ).rejects.toThrow();
    expect(fetchMock).not.toHaveBeenCalled();
  });
});

describe('milestone transport', () => {
  it('lists and creates milestones', async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(js([milestonePayload]))
      .mockResolvedValueOnce(js(milestonePayload, 201));
    vi.stubGlobal('fetch', fetchMock);

    const items = await listRepositoryMilestones(repositoryId);
    expect(items[0]?.title).toBe('v1.0');
    await createRepositoryMilestone(repositoryId, {
      title: 'v1.0',
      due_date: '2026-09-01',
    });
    expect(fetchMock).toHaveBeenLastCalledWith(
      `/api/v1/repos/${repositoryId}/milestones`,
      expect.objectContaining({ method: 'POST' }),
    );
  });

  it('updates and deletes a milestone', async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(js({ ...milestonePayload, state: 'closed' }))
      .mockResolvedValueOnce(new Response(null, { status: 204 }));
    vi.stubGlobal('fetch', fetchMock);

    const updated = await updateRepositoryMilestone(
      repositoryId,
      milestoneId,
      { title: 'v1.0', state: 'closed' },
    );
    expect(updated.state).toBe('closed');
    await deleteRepositoryMilestone(repositoryId, milestoneId);
    expect(fetchMock).toHaveBeenLastCalledWith(
      `/api/v1/repos/${repositoryId}/milestones/${milestoneId}`,
      expect.objectContaining({ method: 'DELETE' }),
    );
  });
});

describe('issue relation transport', () => {
  it('reads issue labels, assignees, and sets the milestone', async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(js({ labels: [labelPayload] }))
      .mockResolvedValueOnce(
        js({ assignees: [{ id: userId, username: 'alice' }] }),
      )
      .mockResolvedValueOnce(js({ milestone: milestonePayload }));
    vi.stubGlobal('fetch', fetchMock);

    expect(await listIssueLabels(repositoryId, issueId)).toHaveLength(1);
    expect(await listIssueAssignees(repositoryId, issueId)).toHaveLength(1);
    const milestone = await setIssueMilestone(
      repositoryId,
      issueId,
      milestoneId,
    );
    expect(milestone?.title).toBe('v1.0');
  });

  it('replaces labels and assignees using PUT', async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(js({ labels: [labelPayload] }))
      .mockResolvedValueOnce(
        js({ assignees: [{ id: userId, username: 'alice' }] }),
      );
    vi.stubGlobal('fetch', fetchMock);

    await replaceIssueLabels(repositoryId, issueId, [labelId]);
    await replaceIssueAssignees(repositoryId, issueId, [userId]);

    expect(fetchMock).toHaveBeenNthCalledWith(
      1,
      `/api/v1/repos/${repositoryId}/issues/${issueId}/labels`,
      expect.objectContaining({
        method: 'PUT',
        body: JSON.stringify({ label_ids: [labelId] }),
      }),
    );
    expect(fetchMock).toHaveBeenNthCalledWith(
      2,
      `/api/v1/repos/${repositoryId}/issues/${issueId}/assignees`,
      expect.objectContaining({
        method: 'PUT',
        body: JSON.stringify({ assignee_ids: [userId] }),
      }),
    );
  });

  it('clears a milestone with a null id', async () => {
    const fetchMock = vi.fn(() => Promise.resolve(js({ milestone: null })));
    vi.stubGlobal('fetch', fetchMock);

    expect(await setIssueMilestone(repositoryId, issueId, null)).toBeNull();
    expect(fetchMock).toHaveBeenCalledWith(
      `/api/v1/repos/${repositoryId}/issues/${issueId}/milestone`,
      expect.objectContaining({
        method: 'PATCH',
        body: JSON.stringify({ milestone_id: null }),
      }),
    );
  });
});

describe('searchAssigneeCandidates', () => {
  it('returns matching users', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(js([{ id: userId, username: 'alice' }])),
    );
    vi.stubGlobal('fetch', fetchMock);

    const matches = await searchAssigneeCandidates(' ali ');
    expect(matches[0]?.username).toBe('alice');
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/users/search?query=ali',
      expect.objectContaining({ credentials: 'same-origin' }),
    );
  });

  it('does not call the API for an empty query', async () => {
    const fetchMock = vi.fn();
    vi.stubGlobal('fetch', fetchMock);
    expect(await searchAssigneeCandidates('   ')).toEqual([]);
    expect(fetchMock).not.toHaveBeenCalled();
  });
});
