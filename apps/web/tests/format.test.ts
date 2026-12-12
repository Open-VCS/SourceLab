import { describe, expect, it } from 'vitest';

import type { Issue, IssueState } from '../src/lib/api/issues';
import type { PullRequest } from '../src/lib/api/pulls';
import type { Repository } from '../src/lib/api/repos';
import {
  computeDashboardStats,
  filterRepositories,
  findRepositoryByQuery,
  repositoryPath,
} from '../src/lib/dashboard/format';
import { formatRelativeTime } from '../src/lib/format-date';

const repository = (overrides: Partial<Repository> = {}): Repository => ({
  id: '11111111-1111-4111-8111-111111111111',
  project_id: '22222222-2222-4222-8222-222222222222',
  owner: 'alice',
  slug: 'source-lab',
  description: 'The SourceLab forge application',
  visibility: 'private',
  archived: false,
  issues_enabled: true,
  pulls_enabled: true,
  provisioning_state: 'active',
  lore_remote_name: 'source-lab',
  lore_remote_url: null,
  created_at: '2026-07-23T12:00:00Z',
  ...overrides,
});

const issue = (state: IssueState): Issue => ({
  id: crypto.randomUUID(),
  repository_id: repository().id,
  title: 'An issue',
  body: '',
  state,
  author_id: '44444444-4444-4444-8444-444444444444',
  author_username: 'alice',
  created_at: '2026-07-24T12:00:00Z',
  updated_at: '2026-07-24T12:00:00Z',
  labels: [],
  milestone: null,
  assignees: [],
  comments_count: 0,
});

const pullRequest = (state: string): PullRequest => ({
  id: crypto.randomUUID(),
  repository_id: repository().id,
  title: 'A pull request',
  description: '',
  state,
  author_id: '44444444-4444-4444-8444-444444444444',
  source_branch: 'feature',
  target_branch: 'main',
  created_at: '2026-07-24T12:00:00Z',
  updated_at: '2026-07-24T12:00:00Z',
});

describe('computeDashboardStats', () => {
  it('counts repositories and only open issues and pull requests', () => {
    const stats = computeDashboardStats(
      [
        repository({ visibility: 'private' }),
        repository({
          id: '33333333-3333-4333-8333-333333333333',
          slug: 'lore-notes',
          visibility: 'public',
        }),
      ],
      [issue('open'), issue('closed'), issue('open')],
      [pullRequest('open'), pullRequest('merged')],
    );

    expect(stats).toEqual({
      repositories: 2,
      openIssues: 2,
      openPullRequests: 1,
      publicRepositories: 1,
      privateRepositories: 1,
    });
  });

  it('reports zero counts for an empty workspace', () => {
    expect(computeDashboardStats([], [], [])).toEqual({
      repositories: 0,
      openIssues: 0,
      openPullRequests: 0,
      publicRepositories: 0,
      privateRepositories: 0,
    });
  });
});

describe('repositoryPath', () => {
  it('builds the canonical owner and repository path', () => {
    expect(repositoryPath(repository())).toBe('/alice/source-lab');
  });
});

describe('findRepositoryByQuery', () => {
  const repositories = [
    repository(),
    repository({ id: '33333333-3333-4333-8333-333333333333', slug: 'lore-notes', owner: 'alice' }),
    repository({ id: '55555555-5555-4555-8555-555555555555', slug: 'shared-lore', owner: 'bob' }),
  ];

  it('prefers an exact owner/slug match', () => {
    expect(findRepositoryByQuery(repositories, 'bob/shared-lore')?.slug).toBe(
      'shared-lore',
    );
  });

  it('matches an exact slug case-insensitively', () => {
    expect(findRepositoryByQuery(repositories, 'SOURCE-LAB')?.slug).toBe(
      'source-lab',
    );
  });

  it('falls back to a unique prefix', () => {
    expect(findRepositoryByQuery(repositories, 'lore')?.slug).toBe('lore-notes');
  });

  it('returns null for blank or unmatched queries', () => {
    expect(findRepositoryByQuery(repositories, '   ')).toBeNull();
    expect(findRepositoryByQuery(repositories, 'missing')).toBeNull();
  });
});

describe('filterRepositories', () => {
  const repositories = [
    repository(),
    repository({
      id: '33333333-3333-4333-8333-333333333333',
      slug: 'lore-notes',
      visibility: 'public',
      description: 'Field notes',
    }),
  ];

  it('returns a copy when the filter is blank', () => {
    const result = filterRepositories(repositories, '');
    expect(result).toEqual(repositories);
    expect(result).not.toBe(repositories);
  });

  it('matches owner, slug, description, and visibility', () => {
    expect(filterRepositories(repositories, 'alice')).toHaveLength(2);
    expect(filterRepositories(repositories, 'field')).toEqual([
      repositories[1],
    ]);
    expect(filterRepositories(repositories, 'public')).toEqual([
      repositories[1],
    ]);
    expect(filterRepositories(repositories, 'missing')).toEqual([]);
  });
});

describe('formatRelativeTime', () => {
  const now = new Date('2026-07-24T12:00:00Z');

  it('formats recent timestamps', () => {
    expect(formatRelativeTime('2026-07-24T11:59:30Z', now)).toBe('just now');
    expect(formatRelativeTime('2026-07-24T11:30:00Z', now)).toBe('30 min ago');
    expect(formatRelativeTime('2026-07-24T09:00:00Z', now)).toBe('3 hr ago');
  });

  it('formats day, week, month, and year spans', () => {
    expect(formatRelativeTime('2026-07-23T12:00:00Z', now)).toBe('yesterday');
    expect(formatRelativeTime('2026-07-21T12:00:00Z', now)).toBe('3 days ago');
    expect(formatRelativeTime('2026-07-10T12:00:00Z', now)).toBe('2 wk ago');
    expect(formatRelativeTime('2026-05-24T12:00:00Z', now)).toBe('2 mo ago');
    expect(formatRelativeTime('2025-07-24T12:00:00Z', now)).toBe('1 yr ago');
  });

  it('reports unavailable dates honestly', () => {
    expect(formatRelativeTime('not-a-date', now)).toBe('Date unavailable');
  });
});
