import { fireEvent, render, waitFor } from '@testing-library/svelte';
import { readFileSync } from 'node:fs';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { createRepository } from '../src/lib/api/create-repo';
import { repositoryResponseSchema } from '../src/lib/api/repos';

const repositoryId = '11111111-1111-4111-8111-111111111111';
const projectId = '22222222-2222-4222-8222-222222222222';
const repositoryPayload = {
  id: repositoryId,
  project_id: projectId,
  slug: 'baseline-repository',
  visibility: 'private',
  provisioning_state: 'active',
  lore_remote_name: 'baseline-repository',
  created_at: '2026-07-23T12:00:00Z',
};

afterEach(() => {
  vi.unstubAllGlobals();
  vi.resetModules();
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
    const create = createRepository(projectId, 'baseline-repository', 'private');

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
  it('navigates to the returned repository ID after successful creation', () => {
    // Given the new-repository route source and its successful create path.
    const source = readFileSync('src/routes/repositories/new/+page.svelte', 'utf8');

    // When the route chooses its post-create navigation target.
    const navigatesToReturnedRepository = /goto\(\s*`\/repos\/\$\{[^}]+\}`\s*\)/.test(source);

    // Then the observable URL target must preserve the exact returned repository ID.
    expect(navigatesToReturnedRepository).toBe(true);
  });
});
