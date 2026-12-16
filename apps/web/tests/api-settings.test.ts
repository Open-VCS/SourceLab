import { afterEach, describe, expect, it, vi } from 'vitest';

import {
  addCollaborator,
  archiveRepository,
  deleteRepository,
  fetchRepositoryPermissions,
  fetchRepositorySettings,
  removeCollaborator,
  repositoryPermissionsSchema,
  repositorySettingsSchema,
  searchUsers,
  transferRepository,
  updateCollaborator,
  updateRepositorySettings,
} from '../src/lib/api/settings';

const repositoryId = '550e8400-e29b-41d4-a716-446655440000';
const userId = '550e8400-e29b-41d4-a716-446655440002';

const settingsPayload = {
  repository: {
    id: repositoryId,
    project_id: '550e8400-e29b-41d4-a716-446655440001',
    slug: 'demo',
    description: 'A demo repository',
    visibility: 'private',
    archived: false,
    issues_enabled: true,
    pulls_enabled: true,
    provisioning_state: 'active',
    lore_remote_name: 'alice/demo',
    lore_remote_url: 'lore://lore.example/alice/demo',
    created_at: '2026-01-15T10:30:00Z',
  },
  owner: { id: userId, username: 'alice' },
  collaborators: [
    {
      id: '550e8400-e29b-41d4-a716-446655440003',
      repository_id: repositoryId,
      user_id: '550e8400-e29b-41d4-a716-446655440004',
      username: 'bob',
      role: 'read',
      created_at: '2026-01-15T10:30:00Z',
    },
  ],
  storage: {
    storage_bytes: 2048,
    revision_count: 4,
    latest_revision: 'abcdef1234567890',
    stats_available: true,
  },
  default_branch_supported: false,
};

afterEach(() => {
  vi.unstubAllGlobals();
  document.cookie = 'sourcelab_csrf=; Max-Age=0; path=/';
});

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

describe('repository settings schemas', () => {
  it('parses a valid settings payload', () => {
    const parsed = repositorySettingsSchema.parse(settingsPayload);
    expect(parsed.repository.slug).toBe('demo');
    expect(parsed.collaborators[0]?.username).toBe('bob');
    expect(parsed.default_branch_supported).toBe(false);
  });

  it('rejects an invalid collaborator role', () => {
    const payload = {
      ...settingsPayload,
      collaborators: [{ ...settingsPayload.collaborators[0], role: 'owner' }],
    };
    expect(() => repositorySettingsSchema.parse(payload)).toThrow();
  });

  it('parses permissions', () => {
    const parsed = repositoryPermissionsSchema.parse({
      can_view: true,
      can_write: false,
      can_admin: false,
      can_create_issue: false,
      can_comment_on_issue: true,
      archived: false,
      issues_enabled: true,
      pulls_enabled: false,
    });
    expect(parsed.pulls_enabled).toBe(false);
    expect(parsed.can_comment_on_issue).toBe(true);
  });
});

describe('repository settings transport', () => {
  it('fetches settings and permissions for the repository', async () => {
    const fetchMock = stubFetch(settingsPayload);
    await fetchRepositorySettings(repositoryId);
    expect(fetchMock).toHaveBeenCalledWith(
      `/api/v1/repos/${repositoryId}/settings?include_storage=false`,
      expect.objectContaining({ credentials: 'same-origin' }),
    );

    stubFetch({
      can_view: true,
      can_write: true,
      can_admin: true,
      can_create_issue: true,
      archived: false,
      issues_enabled: true,
      pulls_enabled: true,
    });
    const permissions = await fetchRepositoryPermissions(repositoryId);
    expect(permissions.can_admin).toBe(true);
    expect(permissions.can_comment_on_issue).toBeUndefined();
  });

  it('sends mutate requests with the CSRF token and re-reads settings', async () => {
    document.cookie = 'sourcelab_csrf=token-123; path=/';
    const fetchMock = vi.fn((path: string, _init?: RequestInit) => {
      if (path.endsWith('/settings?include_storage=false')) {
        return Promise.resolve(
          new Response(JSON.stringify(settingsPayload), { status: 200 }),
        );
      }
      return Promise.resolve(new Response('{}', { status: 200 }));
    });
    vi.stubGlobal('fetch', fetchMock);

    await updateRepositorySettings(repositoryId, {
      slug: 'renamed',
      visibility: 'public',
    });

    const mutation = fetchMock.mock.calls.find(
      ([path]) => path === `/api/v1/repos/${repositoryId}`,
    );
    expect(mutation).toBeTruthy();
    const init = mutation?.[1];
    expect(init?.method).toBe('PATCH');
    const headers = (init?.headers ?? {}) as Record<string, string>;
    expect(headers['X-CSRF-Token']).toBe('token-123');
  });

  it('searches users and manages collaborators', async () => {
    document.cookie = 'sourcelab_csrf=token-123; path=/';
    const collaborator = settingsPayload.collaborators[0];
    const fetchMock = vi.fn((path: string, init?: RequestInit) => {
      if (path.startsWith('/api/v1/users/search')) {
        return Promise.resolve(
          new Response(JSON.stringify([{ id: userId, username: 'alice' }]), {
            status: 200,
          }),
        );
      }
      if (init?.method === 'DELETE') {
        return Promise.resolve(new Response(null, { status: 204 }));
      }
      return Promise.resolve(
        new Response(JSON.stringify(collaborator), { status: 200 }),
      );
    });
    vi.stubGlobal('fetch', fetchMock);

    expect((await searchUsers('al')).map((user) => user.username)).toEqual([
      'alice',
    ]);
    await addCollaborator(repositoryId, userId, 'write');
    await updateCollaborator(repositoryId, userId, 'admin');
    await removeCollaborator(repositoryId, userId);
    expect(fetchMock).toHaveBeenCalledWith(
      `/api/v1/repos/${repositoryId}/collaborators/${userId}`,
      expect.objectContaining({ method: 'DELETE' }),
    );
  });

  it('archives, transfers, and confirms deletion', async () => {
    document.cookie = 'sourcelab_csrf=token-123; path=/';
    const fetchMock = vi.fn((_path: string, _init?: RequestInit) =>
      Promise.resolve(new Response(null, { status: 204 })),
    );
    vi.stubGlobal('fetch', fetchMock);

    await archiveRepository(repositoryId);
    await transferRepository(repositoryId, userId);
    await deleteRepository(repositoryId, 'demo');

    const deleteCall = fetchMock.mock.calls.find(
      ([path, init]) =>
        path === `/api/v1/repos/${repositoryId}` && init?.method === 'DELETE',
    );
    expect(deleteCall).toBeTruthy();
    expect(deleteCall?.[1]?.body).toBe(JSON.stringify({ confirm: 'demo' }));
    expect(
      fetchMock.mock.calls.some(([path]) => String(path).endsWith('/transfer')),
    ).toBe(true);
  });

  it('surfaces server errors', async () => {
    stubFetch({ error: 'insufficient permissions' }, 403);
    await expect(fetchRepositorySettings(repositoryId)).rejects.toThrow(
      'insufficient permissions',
    );
  });
});
