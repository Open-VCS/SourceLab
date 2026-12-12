import { afterEach, describe, expect, it, vi } from 'vitest';
import { fetchOptionalReadme } from '../src/lib/api/lore';
import { fetchTeamProfile } from '../src/lib/api/teams';

const team = { name: 'Game Studio', slug: 'game-studio', view: 'public', repositories: [], next_offset: null };
const readme = { path: 'README.md', content: '# Game Studio', revision: 'revision' };
const event = 'versionlab:web-policy-required';

afterEach(() => {
  vi.unstubAllGlobals();
});

describe.each([
  {
    name: 'team profile',
    read: (signal?: AbortSignal) => fetchTeamProfile('game/studio', true, 5, signal),
    url: '/api/v1/team-profiles/game%2Fstudio?offset=5&view=public',
    payload: team,
    error: 'Could not load the team.',
  },
  {
    name: 'optional README',
    read: (signal?: AbortSignal) => fetchOptionalReadme('id/with slash', signal),
    url: '/api/v1/repos/id%2Fwith%20slash/readme',
    payload: readme,
    error: 'Could not load the team README.',
  },
])('$name transport', ({ read, url, payload, error }) => {
  it('validates the response and preserves uncached same-origin reads with the caller signal', async () => {
    const fetchMock = vi.fn(async () => Response.json(payload));
    const { signal } = new AbortController();
    vi.stubGlobal('fetch', fetchMock);

    await expect(read(signal)).resolves.toEqual(payload);
    expect(fetchMock).toHaveBeenCalledWith(
      url,
      expect.objectContaining({ cache: 'no-store', credentials: 'same-origin', signal }),
    );
  });

  it('leaves concealed or missing resources absent without attempting to parse the body', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('not JSON', { status: 404 })));

    await expect(read()).resolves.toBeUndefined();
  });

  it('dispatches the shared policy signal on policy denial without changing the displayed error', async () => {
    const policyRequired = vi.fn();
    window.addEventListener(event, policyRequired);
    try {
      const fetchMock = vi.fn()
        .mockResolvedValueOnce(new Response(null, { status: 403 }))
        .mockResolvedValueOnce(new Response(null, {
          status: 403,
          headers: { 'X-VersionLab-Web-Policy': 'required' },
        }));
      vi.stubGlobal('fetch', fetchMock);

      await expect(read()).rejects.toThrow(error);
      expect(policyRequired).not.toHaveBeenCalled();
      await expect(read()).rejects.toThrow(error);
      expect(policyRequired).toHaveBeenCalledTimes(1);
    } finally {
      window.removeEventListener(event, policyRequired);
    }
  });

  it('preserves cancellation without reporting a resource error', async () => {
    vi.stubGlobal('fetch', vi.fn(async (_path: string, init: RequestInit) => {
      init.signal?.throwIfAborted();
      return Response.json(payload);
    }));
    const controller = new AbortController();
    controller.abort();

    await expect(read(controller.signal)).rejects.toMatchObject({ name: 'AbortError' });
  });
});
