import { cleanup } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { createRepository } from '../src/lib/api/create-repo';
import { repositoryResponseSchema } from '../src/lib/api/repos';

vi.mock('$lib/instance-info.svelte', () => ({
  instanceInfo: { ready: true, readOnly: false, canCreateRepository: true, canMakeRepositoryPublic: true, defaultRepositoryVisibility: 'private' },
}));

const projectId = '22222222-2222-4222-8222-222222222222';
const repositoryId = '11111111-1111-4111-8111-111111111111';
const validPayload = {
  id: repositoryId,
  project_id: projectId,
  owner: 'testuser',
  slug: 'my-repo',
  description: '',
  visibility: 'private',
  archived: false,
  issues_enabled: true,
  pulls_enabled: true,
  provisioning_state: 'active',
  lore_remote_name: 'my-repo',
  lore_remote_url: null,
  created_at: '2026-07-23T12:00:00Z',
};

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  vi.doUnmock('$app/navigation');
  vi.doUnmock('$app/state');
  vi.doUnmock('$lib/api/create-repo');
  vi.doUnmock('$lib/api/projects');
  vi.doUnmock('$lib/auth.svelte');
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
      repositoryResponseSchema.parse({
        ...validPayload,
        provisioning_state: 42,
      }),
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
        Promise.resolve(
          new Response(JSON.stringify(validPayload), { status: 200 }),
        ),
      ),
    );

    const result = await createRepository({ projectId, slug: 'my-repo', visibility: 'private', description: 'My notes' });
    expect(result).toEqual(validPayload);
  });

  it('encodes the project ID in the request path', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(new Response(JSON.stringify(validPayload), { status: 200 })),
    );
    vi.stubGlobal('fetch', fetchMock);

    await createRepository({ projectId: 'group/nested', slug: 'my-repo', visibility: 'private' });

    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/projects/group%2Fnested/repos',
      expect.objectContaining({ method: 'POST' }),
    );
  });

  it('throws the server error message from the error envelope', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'slug exists' }), {
            status: 409,
          }),
        ),
      ),
    );

    await expect(
      createRepository({ projectId, slug: 'my-repo', visibility: 'private', description: 'My notes' }),
    ).rejects.toThrow('slug exists');
  });

  it('throws a status-based fallback when error response has no body', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(null, { status: 500 }))),
    );

    await expect(
      createRepository({ projectId, slug: 'my-repo', visibility: 'private', description: 'My notes' }),
    ).rejects.toThrow('Repository API returned 500');
  });
});

describe('new repository page', () => {
  it('renders the form and updates the description character count', async () => {
    vi.resetModules();
    vi.doMock('$app/navigation', () => ({ goto: vi.fn() }));
    vi.doMock('$app/state', () => ({}));
    vi.doMock('$lib/api/create-repo', () => ({ createRepository: vi.fn() }));
    vi.doMock('$lib/api/projects', () => ({
      fetchRepositoryDestinations: vi
        .fn()
        .mockResolvedValue([{ id: projectId, name: 'SourceLab', personal_default: true }]),
    }));
    vi.doMock('$lib/auth.svelte', () => ({
      authState: {
        status: 'authenticated',
        isAuthenticated: true,
        user: { username: 'alice' },
      },
      initialiseAuth: vi.fn(),
    }));

    const { default: NewRepositoryPage } = await import(
      '../src/routes/repositories/new/+page.svelte'
    );
    const { fireEvent, render, waitFor } = await import(
      '@testing-library/svelte'
    );
    const view = render(NewRepositoryPage);

    await waitFor(() => expect(view.getByText('SourceLab (personal)')).toBeTruthy());
    const description = view.container.querySelector('textarea');
    if (!(description instanceof HTMLTextAreaElement)) {
      throw new Error('Description field was not rendered');
    }
    await fireEvent.input(description, {
      target: { value: 'A short description' },
    });
    expect(view.getByText('19 / 350 characters')).toBeTruthy();
  });

  it('does not submit when the repository name is invalid', async () => {
    cleanup();
    vi.resetModules();
    const create = vi.fn();
    vi.doMock('$app/navigation', () => ({ goto: vi.fn() }));
    vi.doMock('$app/state', () => ({}));
    vi.doMock('$lib/api/create-repo', () => ({ createRepository: create }));
    vi.doMock('$lib/api/projects', () => ({
      fetchRepositoryDestinations: vi
        .fn()
        .mockResolvedValue([{ id: projectId, name: 'SourceLab', personal_default: true }]),
    }));
    vi.doMock('$lib/auth.svelte', () => ({
      authState: {
        status: 'authenticated',
        isAuthenticated: true,
        user: { username: 'alice' },
      },
      initialiseAuth: vi.fn(),
    }));

    const { default: NewRepositoryPage } = await import(
      '../src/routes/repositories/new/+page.svelte'
    );
    const { fireEvent, render } = await import('@testing-library/svelte');
    const view = render(NewRepositoryPage);

    await new Promise((resolve) => setTimeout(resolve, 0));
    const form = view.container.querySelector('form');
    if (!(form instanceof HTMLFormElement))
      throw new Error('Form was not rendered');
    await fireEvent.submit(form);
    expect(create).not.toHaveBeenCalled();
  });

  it('allows retrying a failed project lookup and blocks submission without a destination', async () => {
    cleanup();
    vi.resetModules();
    const create = vi.fn();
    const destinations = vi.fn()
      .mockRejectedValueOnce(new Error('lookup failed'))
      .mockResolvedValueOnce([]);
    vi.doMock('$app/navigation', () => ({ goto: vi.fn() }));
    vi.doMock('$app/state', () => ({}));
    vi.doMock('$lib/api/projects', () => ({ fetchRepositoryDestinations: destinations }));
    vi.doMock('$lib/api/create-repo', () => ({ createRepository: create }));
    vi.doMock('$lib/auth.svelte', () => ({
      authState: { status: 'authenticated', isAuthenticated: true },
      initialiseAuth: vi.fn(),
    }));

    const { default: NewRepositoryPage } = await import('../src/routes/repositories/new/+page.svelte');
    const { fireEvent, render, within } = await import('@testing-library/svelte');
    const view = render(NewRepositoryPage);
    const form = within(view.container);

    expect((await form.findByRole('alert')).textContent).toContain('Could not load projects');
    await fireEvent.input(form.getByLabelText('Repository name *'), { target: { value: 'demo' } });
    await fireEvent.click(form.getByRole('button', { name: 'Retry loading projects' }));
    expect((await form.findByRole('status')).textContent).toContain('Maintainer or Owner');
    const submit = form.getByRole('button', { name: 'Create repository' });
    expect(submit.hasAttribute('disabled')).toBe(true);
    expect(create).not.toHaveBeenCalled();
    view.unmount();
  });

  it('shows the API error when repository creation fails', async () => {
    cleanup();
    vi.resetModules();
    vi.doMock('$app/navigation', () => ({ goto: vi.fn() }));
    vi.doMock('$app/state', () => ({}));
    vi.doMock('$lib/api/create-repo', () => ({
      createRepository: vi
        .fn()
        .mockRejectedValue(new Error('slug already exists')),
    }));
    vi.doMock('$lib/api/projects', () => ({
      fetchRepositoryDestinations: vi
        .fn()
        .mockResolvedValue([{ id: projectId, name: 'SourceLab', personal_default: true }]),
    }));
    vi.doMock('$lib/auth.svelte', () => ({
      authState: {
        status: 'authenticated',
        isAuthenticated: true,
        user: { username: 'alice' },
      },
      initialiseAuth: vi.fn(),
    }));

    const { default: NewRepositoryPage } = await import(
      '../src/routes/repositories/new/+page.svelte'
    );
    const { fireEvent, render } = await import('@testing-library/svelte');
    const view = render(NewRepositoryPage);
    await new Promise((resolve) => setTimeout(resolve, 0));
    const nameInput =
      view.container.querySelector<HTMLInputElement>('input[type="text"]');
    if (!nameInput) throw new Error('Repository name field was not rendered');
    await fireEvent.input(nameInput, {
      target: { value: 'demo' },
    });
    const submit = Array.from(
      view.container.querySelectorAll<HTMLButtonElement>(
        'button[type="submit"]',
      ),
    ).find((button) => !button.hasAttribute('disabled'));
    if (!submit) throw new Error('Create button was not rendered');
    await fireEvent.click(submit);

    expect((await view.findByRole('alert')).textContent).toContain(
      'slug already exists',
    );
  });
});

describe('createRepository CSRF', () => {
  it('sends X-CSRF-Token header when sourcelab_csrf cookie exists', async () => {
    vi.spyOn(document, 'cookie', 'get').mockReturnValue(
      'sourcelab_csrf=test-csrf-token-value',
    );

    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify(validPayload), { status: 200 }),
      ),
    );
    vi.stubGlobal('fetch', fetchMock);

    await createRepository({ projectId, slug: 'my-repo', visibility: 'private', description: 'My notes' });

    expect(fetchMock).toHaveBeenCalledWith(
      expect.stringContaining(`/api/v1/projects/${projectId}/repos`),
      expect.objectContaining({
        body: JSON.stringify({ slug: 'my-repo', visibility: 'private', description: 'My notes' }),
        headers: expect.objectContaining({
          'X-CSRF-Token': 'test-csrf-token-value',
        }),
      }),
    );
  });

  it('does not send X-CSRF-Token header when no CSRF cookie exists', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify(validPayload), { status: 200 }),
      ),
    );
    vi.stubGlobal('fetch', fetchMock);

    await createRepository({ projectId, slug: 'my-repo', visibility: 'private', description: 'My notes' });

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
