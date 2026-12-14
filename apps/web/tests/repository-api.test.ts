import { fireEvent, render, waitFor } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { createRepository } from '../src/lib/api/create-repo';
import { repositoryResponseSchema } from '../src/lib/api/repos';

vi.mock('$lib/instance-info.svelte', async () =>
  (await import('./fixtures/repository-creation-instance')).repositoryCreationInstance,
);

const repositoryId = '11111111-1111-4111-8111-111111111111';
const projectId = '22222222-2222-4222-8222-222222222222';
const repositoryPayload = {
  id: repositoryId,
  project_id: projectId,
  owner: 'testuser',
  slug: 'baseline-repository',
  description: '',
  visibility: 'private',
  archived: false,
  issues_enabled: true,
  pulls_enabled: true,
  provisioning_state: 'active',
  lore_remote_name: 'baseline-repository',
  lore_remote_url: null,
  created_at: '2026-07-23T12:00:00Z',
};

afterEach(() => {
  vi.unstubAllGlobals();
  vi.doUnmock('$app/navigation');
  vi.doUnmock('$lib/api/create-repo');
  vi.doUnmock('$lib/api/projects');
  vi.doUnmock('$lib/auth.svelte');
});

describe('repository API baseline characterization', () => {
  it('parses the current valid repository payload and rejects malformed input', () => {
    // Given a complete repository response, the current boundary returns its typed shape.
    const parsed = repositoryResponseSchema.parse(repositoryPayload);

    // When the payload is malformed, the current boundary rejects it.
    expect(parsed.id).toBe(repositoryId);
    expect(() => repositoryResponseSchema.parse({ ...repositoryPayload, id: 'malformed-id' })).toThrow();
    expect(() => repositoryResponseSchema.parse({ ...repositoryPayload, provisioning_state: 42 })).toThrow();
  });

  it('retains the server error envelope when repository creation fails', async () => {
    // Given the repository endpoint returns the server's error envelope.
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(JSON.stringify({ error: 'Repository slug already exists' }), { status: 409 }))),
    );

    // When repository creation is attempted.
    const create = createRepository({ projectId, slug: 'baseline-repository', visibility: 'private' });

    // Then the observable client error retains the server message.
    await expect(create).rejects.toThrow('Repository slug already exists');
  });
});

describe('repository API missing behavior', () => {
  it('fetches one repository by ID through a typed client seam', async () => {
    // Given a valid repository response for one exact repository ID.
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(JSON.stringify(repositoryPayload), { status: 200 }))),
    );
    const api = await import('../src/lib/api/repos');

    // When the typed single-repository seam is requested.
    expect('fetchRepository' in api).toBe(true);
    if (!('fetchRepository' in api)) return;
    const fetchRepository = api.fetchRepository as (id: string) => Promise<typeof repositoryPayload>;
    const result = await fetchRepository(repositoryId);

    // Then the returned value is the validated repository for that ID, not an untyped payload.
    expect(result).toEqual(repositoryPayload);
  });
});

describe('repository creation navigation missing behavior', () => {
  it('navigates to the returned repository ID after success and does not navigate on failure', async () => {
    // Given an authenticated form with one failed create followed by one successful create.
    const goto = vi.fn(() => Promise.resolve());
    vi.doMock('$app/navigation', () => ({ goto }));
    vi.doMock('$lib/auth.svelte', () => ({
      authState: { status: 'authenticated', isAuthenticated: true, user: { username: 'alice' } },
      initialiseAuth: vi.fn(),
    }));
    vi.doMock('$lib/api/projects', () => ({
      fetchRepositoryDestinations: vi.fn(() => Promise.resolve([{ id: projectId, name: 'Alice', personal_default: true }])),
    }));
    vi.doMock('$lib/api/create-repo', () => ({
      createRepository: vi
        .fn()
        .mockRejectedValueOnce(new Error('Repository creation failed'))
        .mockResolvedValue(repositoryPayload),
    }));

    const { default: NewRepositoryPage } = await import('../src/routes/repositories/new/+page.svelte');
    const view = render(NewRepositoryPage);
    const repositoryName = await waitFor(() => view.getByLabelText('Repository name *'));
    await waitFor(() => expect((view.getByRole('combobox', { name: /^Project/ }) as HTMLSelectElement).value).toBe(projectId));
    const form = view.getByRole('button', { name: 'Create repository' }).closest('form');
    if (!(form instanceof HTMLFormElement)) throw new Error('Repository form was not rendered');

    // When the failed creation is submitted, the route reports the error without navigation.
    await fireEvent.input(repositoryName, { target: { value: 'baseline-repository' } });
    await fireEvent.submit(form);
    await waitFor(() => expect(view.getByRole('alert').textContent).toContain('Repository creation failed'));
    expect(goto).not.toHaveBeenCalled();

    // When the successful creation is submitted, navigation exposes the returned repository ID.
    await fireEvent.submit(form);

    // Then the observable destination is the returned repository URL, not a generic dashboard.
    await waitFor(() => expect(goto).toHaveBeenCalledWith(`/${repositoryPayload.owner}/${repositoryPayload.slug}`));
  });
});
