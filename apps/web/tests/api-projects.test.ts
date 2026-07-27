import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  projectResponseSchema,
  userProjectsResponseSchema,
  fetchUserProjects,
  fetchUserDefaultProject,
} from '../src/lib/api/projects';

const validProject = {
  id: '550e8400-e29b-41d4-a716-446655440000',
  organisation_id: '550e8400-e29b-41d4-a716-446655440001',
  name: 'My Project',
  slug: 'my-project',
  created_at: '2026-01-15T10:30:00Z',
};

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('projectResponseSchema', () => {
  it('parses a valid project payload', () => {
    const payload: unknown = validProject;
    const result = projectResponseSchema.parse(payload);
    expect(result).toEqual(validProject);
  });

  it('rejects payload with missing id', () => {
    const payload: unknown = {
      organisation_id: '550e8400-e29b-41d4-a716-446655440001',
      name: 'My Project',
      slug: 'my-project',
      created_at: '2026-01-15T10:30:00Z',
    };
    expect(() => projectResponseSchema.parse(payload)).toThrow();
  });

  it('rejects payload with non-uuid id', () => {
    const payload: unknown = { ...validProject, id: 'not-a-uuid' };
    expect(() => projectResponseSchema.parse(payload)).toThrow();
  });

  it('rejects payload with missing organisation_id', () => {
    const payload: unknown = {
      id: '550e8400-e29b-41d4-a716-446655440000',
      name: 'My Project',
      slug: 'my-project',
      created_at: '2026-01-15T10:30:00Z',
    };
    expect(() => projectResponseSchema.parse(payload)).toThrow();
  });

  it('rejects payload with empty name', () => {
    const payload: unknown = { ...validProject, name: '' };
    expect(() => projectResponseSchema.parse(payload)).toThrow();
  });

  it('rejects payload with empty slug', () => {
    const payload: unknown = { ...validProject, slug: '' };
    expect(() => projectResponseSchema.parse(payload)).toThrow();
  });

  it('rejects payload with missing created_at', () => {
    const payload: unknown = {
      id: '550e8400-e29b-41d4-a716-446655440000',
      organisation_id: '550e8400-e29b-41d4-a716-446655440001',
      name: 'My Project',
      slug: 'my-project',
    };
    expect(() => projectResponseSchema.parse(payload)).toThrow();
  });
});

describe('userProjectsResponseSchema', () => {
  it('parses an array of valid projects', () => {
    const payload: unknown = [validProject];
    const result = userProjectsResponseSchema.parse(payload);
    expect(result).toEqual([validProject]);
  });

  it('parses an empty array', () => {
    const payload: unknown = [];
    const result = userProjectsResponseSchema.parse(payload);
    expect(result).toEqual([]);
  });

  it('rejects payload with an invalid item', () => {
    const payload: unknown = [{ ...validProject, id: 'bad' }];
    expect(() => userProjectsResponseSchema.parse(payload)).toThrow();
  });
});

describe('fetchUserProjects', () => {
  it('returns an array of projects on success', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify([validProject]), { status: 200 }),
      ),
    );
    vi.stubGlobal('fetch', fetchMock);

    const result = await fetchUserProjects();
    expect(result).toEqual([validProject]);
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/user/projects',
      expect.objectContaining({ credentials: 'same-origin' }),
    );
  });

  it('throws on error response', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'Failed to fetch projects' }), {
            status: 500,
          }),
        ),
      ),
    );

    await expect(fetchUserProjects()).rejects.toThrow(
      'Failed to fetch projects',
    );
  });
});

describe('fetchUserDefaultProject', () => {
  it('returns a single project on success', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify(validProject), { status: 200 }),
      ),
    );
    vi.stubGlobal('fetch', fetchMock);

    const result = await fetchUserDefaultProject();
    expect(result).toEqual(validProject);
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/user/default-project',
      expect.objectContaining({ credentials: 'same-origin' }),
    );
  });

  it('throws on error response', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'No default project' }), {
            status: 404,
          }),
        ),
      ),
    );

    await expect(fetchUserDefaultProject()).rejects.toThrow(
      'No default project',
    );
  });
});
