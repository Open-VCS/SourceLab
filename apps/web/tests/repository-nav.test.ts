import { cleanup, fireEvent, render, within } from '@testing-library/svelte';
import type { Component } from 'svelte';
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import RepositoryNav from '../src/lib/components/RepositoryNav.svelte';

const repositoryId = '550e8400-e29b-41d4-a716-446655440000';
const projectId = '550e8400-e29b-41d4-a716-446655440001';
const ownerId = '550e8400-e29b-41d4-a716-446655440002';

const repository = {
  id: repositoryId,
  project_id: projectId,
  owner: 'alice',
  slug: 'demo-repository',
  description: 'A demo repository',
  visibility: 'public',
  archived: false,
  issues_enabled: true,
  pulls_enabled: true,
  provisioning_state: 'active',
  lore_remote_name: 'demo-repository',
  lore_remote_url: 'https://lore.example/demo-repository',
  created_at: '2026-01-01T00:00:00Z',
};

const settings = {
  repository: {
    id: repositoryId,
    project_id: projectId,
    slug: 'demo-repository',
    description: 'A demo repository',
    visibility: 'public',
    archived: false,
    issues_enabled: true,
    pulls_enabled: false,
    provisioning_state: 'active',
    lore_remote_name: 'demo-repository',
    lore_remote_url: 'https://lore.example/demo-repository',
    created_at: '2026-01-01T00:00:00Z',
  },
  owner: { id: ownerId, username: 'alice' },
  collaborators: [],
  storage: {
    storage_bytes: 1024,
    revision_count: 2,
    latest_revision: 'abcdef1234567890',
    stats_available: true,
  },
  default_branch_supported: false,
};

const issue = {
  id: 'issue-1',
  repository_id: repositoryId,
  title: 'Example issue',
  body: 'Example body',
  state: 'open',
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
};

const history = {
  entries: [
    { revision: 'abcdef1234567890', summary: 'Initial commit' },
    { revision: '1234567890abcdef', summary: 'Second commit' },
  ],
  has_more: false,
  total: 2,
};

let currentUrl = new URL('http://localhost/alice/demo-repository');

beforeAll(() => {
  vi.doMock('$app/navigation', () => ({ goto: vi.fn() }));
  vi.doMock('$app/state', () => ({
    page: {
      params: {
        username: 'alice',
        reponame: 'demo-repository',
        issue_id: 'issue-1',
      },
      get url() {
        return currentUrl;
      },
    },
  }));
  vi.doMock('$lib/auth.svelte', () => ({
    authState: {
      status: 'authenticated',
      isAuthenticated: true,
      user: {
        id: ownerId,
        username: 'alice',
        email: 'alice@example.com',
        created_at: '2026-01-01T00:00:00Z',
      },
    },
    initialiseAuth: vi.fn(),
  }));
  vi.doMock('$lib/api/repos', () => ({
    fetchRepositoryByOwnerAndSlug: vi.fn().mockResolvedValue(repository),
    fetchRepositoryOpenCounts: vi.fn().mockResolvedValue({ open_issues: 0, open_pull_requests: 0 }),
  }));
  vi.doMock('$lib/api/lore', () => ({
    fetchHistory: vi.fn().mockResolvedValue(history),
    fetchRepositoryPulls: vi.fn().mockResolvedValue({ items: [], total: 0, page: 1, per_page: 20, total_pages: 0 }),
    fetchRepositoryStar: vi
      .fn()
      .mockResolvedValue({ starred: false, count: 0 }),
    fetchBranchCatalog: vi.fn().mockResolvedValue({ branches: [], default_id: '', can_publish: false }),
    fetchRepositoryBranches: vi.fn().mockResolvedValue({ branches: [] }),
    fetchReadme: vi
      .fn()
      .mockResolvedValue({ content: '# Demo repository', path: 'README.md' }),
    fetchTree: vi
      .fn()
      .mockResolvedValue({ entries: [], revision: 'abcdef1234567890' }),
    fetchFile: vi.fn(),
    fetchCompare: vi.fn().mockResolvedValue({
      base: '1234567890abcdef',
      head: 'abcdef1234567890',
      files: [],
      files_changed: 0,
      additions: 0,
      deletions: 0,
    }),
    rawFileUrl: vi.fn().mockReturnValue('/raw'),
  }));
  vi.doMock('$lib/api/issues', () => ({
    listRepositoryIssues: vi.fn().mockResolvedValue({
      items: [],
      total: 0,
      page: 1,
      per_page: 20,
      total_pages: 0,
    }),
    getRepositoryIssue: vi.fn().mockResolvedValue(issue),
    listIssueComments: vi.fn().mockResolvedValue({ items: [] }),
    createRepositoryIssue: vi.fn(),
    updateIssue: vi.fn(),
    createIssueComment: vi.fn(),
    closeRepositoryIssue: vi.fn(),
    updateRepositoryIssue: vi.fn(),
  }));
  vi.doMock('$lib/api/settings', () => ({
    fetchRepositoryPermissions: vi.fn().mockResolvedValue({
      can_view: true,
      can_write: true,
      can_admin: true,
      archived: false,
      issues_enabled: true,
      pulls_enabled: false,
    }),
    fetchRepositorySettings: vi.fn().mockResolvedValue(settings),
    updateRepositorySettings: vi.fn().mockResolvedValue(settings),
    searchUsers: vi.fn().mockResolvedValue([]),
    addCollaborator: vi.fn(),
    updateCollaborator: vi.fn(),
    removeCollaborator: vi.fn(),
    archiveRepository: vi.fn(),
    unarchiveRepository: vi.fn(),
    transferRepository: vi.fn(),
    deleteRepository: vi.fn(),
  }));
  vi.doMock('$lib/api/issue-dependencies', () => ({
    getIssueDependencies: vi.fn().mockResolvedValue({ blocked_by: [], blocks: [], can_edit: true, limit: 100 }),
    changeIssueDependency: vi.fn(),
  }));
  vi.doMock('$lib/api/issue-hierarchy', () => ({
    getIssueHierarchy: vi.fn().mockResolvedValue({ parent: null, children: [], can_edit: true, limit: 100 }),
    changeSubIssue: vi.fn(),
  }));
  vi.doMock('$lib/api/labels', () => ({
    listRepositoryLabels: vi.fn().mockResolvedValue([]),
    listRepositoryMilestones: vi.fn().mockResolvedValue([]),
    createRepositoryLabel: vi.fn(),
    updateRepositoryLabel: vi.fn(),
    deleteRepositoryLabel: vi.fn(),
    createRepositoryMilestone: vi.fn(),
    updateRepositoryMilestone: vi.fn(),
    deleteRepositoryMilestone: vi.fn(),
    replaceIssueLabels: vi.fn(),
    replaceIssueAssignees: vi.fn(),
    setIssueMilestone: vi.fn(),
    searchAssigneeCandidates: vi.fn().mockResolvedValue([]),
  }));
});

afterEach(() => {
  cleanup();
});

type RouteCase = {
  name: string;
  path: string;
  activeLabel: 'Code' | 'Issues' | 'Branches' | 'Commits' | 'Compare' | 'General' | 'Pull requests' | 'Usage';
  load: () => Promise<{ default: Component }>;
};

const routes: RouteCase[] = [
  {
    name: 'repository code page',
    path: '/alice/demo-repository',
    activeLabel: 'Code',
    load: () => import('../src/routes/[username]/[reponame]/+page.svelte'),
  },
  {
    name: 'pull requests view',
    path: '/alice/demo-repository?view=pulls',
    activeLabel: 'Pull requests',
    load: () => import('../src/routes/[username]/[reponame]/+page.svelte'),
  },
  {
    name: 'branches page',
    path: '/alice/demo-repository/branches',
    activeLabel: 'Branches',
    load: () => import('../src/routes/[username]/[reponame]/branches/+page.svelte'),
  },
  {
    name: 'commits page',
    path: '/alice/demo-repository/commits',
    activeLabel: 'Commits',
    load: () =>
      import('../src/routes/[username]/[reponame]/commits/+page.svelte'),
  },
  {
    name: 'compare page',
    path: '/alice/demo-repository/compare',
    activeLabel: 'Compare',
    load: () =>
      import('../src/routes/[username]/[reponame]/compare/+page.svelte'),
  },
  {
    name: 'issues list page',
    path: '/alice/demo-repository/issues',
    activeLabel: 'Issues',
    load: () =>
      import('../src/routes/[username]/[reponame]/issues/+page.svelte'),
  },
  {
    name: 'issue detail page',
    path: '/alice/demo-repository/issues/issue-1',
    activeLabel: 'Issues',
    load: () =>
      import(
        '../src/routes/[username]/[reponame]/issues/[issue_id]/+page.svelte'
      ),
  },
  {
    name: 'direct new issue page',
    path: '/alice/demo-repository/issues/new',
    activeLabel: 'Issues',
    load: () => import('../src/routes/[username]/[reponame]/issues/new/+page.svelte'),
  },
  {
    name: 'settings page',
    path: '/alice/demo-repository/settings',
    activeLabel: 'General',
    load: () =>
      import('../src/routes/[username]/[reponame]/settings/+page.svelte'),
  },
];

const tabHrefs = {
  Code: '/alice/demo-repository',
  Issues: '/alice/demo-repository/issues',
  'Pull requests': '/alice/demo-repository?view=pulls',
  Branches: '/alice/demo-repository/branches',
  Commits: '/alice/demo-repository/commits',
  Compare: '/alice/demo-repository/compare',
  Milestones: '/alice/demo-repository/milestones',
  Usage: '/alice/demo-repository/usage',
} as const;

describe('repository navigation across repository routes', () => {
  for (const route of routes) {
    it(`renders the same tab set and active state on the ${route.name}`, async () => {
      currentUrl = new URL(`http://localhost${route.path}`);
      const { default: Page } = await route.load();
      const { default: RepositoryRoute } = await import('./fixtures/RepositoryRoute.svelte');
      const view = render(RepositoryRoute, { props: { Page } });

      // Settings is the last tab to resolve on pages that read permissions.
      await view.findByRole('button', { name: 'Settings' });

      const nav = view.getByRole('navigation', {
        name: 'Repository navigation',
      });
      for (const [label, href] of Object.entries(tabHrefs)) {
        expect(
          within(nav).getByRole('link', { name: label }).getAttribute('href'),
        ).toBe(href);
      }

      const activeTabs = nav.querySelectorAll('[aria-current="page"]');
      expect(activeTabs).toHaveLength(1);
      expect(activeTabs[0]?.textContent?.trim()).toBe(route.activeLabel);
      expect(activeTabs[0]?.classList.contains('repo-tab--active')).toBe(true);
    });
  }
});

describe('repository navigation gating', () => {
  it('suppresses Issues and Settings when they are not available', () => {
    const view = render(RepositoryNav, {
      props: {
        owner: 'alice',
        repo: 'demo-repository',
        active: 'code' as const,
        issuesEnabled: false,
        canAdmin: false,
      },
    });

    const nav = view.getByRole('navigation', { name: 'Repository navigation' });
    expect(within(nav).queryByRole('link', { name: /Issues/ })).toBeNull();
    expect(within(nav).queryByRole('link', { name: 'Milestones' })).toBeNull();
    expect(within(nav).queryByRole('button', { name: 'Settings' })).toBeNull();
    expect(within(nav).queryByRole('link', { name: 'Usage' })).toBeNull();
  });

  it('expands distinct settings pages without putting Usage or Milestones in the group', async () => {
    const view = render(RepositoryNav, {
      props: {
        owner: 'alice', repo: 'demo-repository', active: 'usage', issuesEnabled: true, canAdmin: true,
      },
    });
    const toggle = view.getByRole('button', { name: 'Settings' });
    expect(toggle.getAttribute('aria-expanded')).toBe('false');
    await fireEvent.click(toggle);
    expect(toggle.getAttribute('aria-expanded')).toBe('true');
    const settingsList = view.container.querySelector(`[id="${toggle.getAttribute('aria-controls')}"]`);
    if (!(settingsList instanceof HTMLElement)) throw new Error('Settings navigation did not render');
    const group = within(settingsList);
    for (const [label, suffix] of [
      ['General', ''], ['Repository', '/repository'], ['Collaborators', '/access'],
      ['Access tokens', '/access-tokens'], ['Mirrors', '/mirrors'], ['Pull request rules', '/pulls'], ['Labels', '/labels'],
      ['Issue fields', '/issue-fields'],
    ]) {
      expect(group.getByRole('link', { name: label }).getAttribute('href')).toBe(`/alice/demo-repository/settings${suffix}`);
    }
    expect(group.queryByRole('link', { name: 'Milestones' })).toBeNull();
    expect(group.queryByRole('link', { name: 'Usage' })).toBeNull();
    expect(view.getByRole('link', { name: 'Usage' }).getAttribute('aria-current')).toBe('page');
  });

  it('shows the open issue count only when it is positive', () => {
    const view = render(RepositoryNav, {
      props: {
        owner: 'alice',
        repo: 'demo-repository',
        active: 'issues' as const,
        issuesEnabled: true,
        canAdmin: false,
        openIssuesCount: 0,
      },
    });
    expect(view.getByRole('link', { name: 'Issues' }).hasAttribute('aria-describedby')).toBe(false);

    cleanup();

    const withIssues = render(RepositoryNav, {
      props: {
        owner: 'alice',
        repo: 'demo-repository',
        active: 'issues' as const,
        issuesEnabled: true,
        canAdmin: false,
        openIssuesCount: 7,
        pullsEnabled: true,
        openPullsCount: 2,
      },
    });
    expect(withIssues.getByRole('link', { name: 'Issues' }).textContent?.trim()).toContain('7');
    for (const [label, value] of [['Issues', '7 open issues'], ['Pull requests', '2 open pull requests']]) {
      const description = withIssues.getByRole('link', { name: label }).getAttribute('aria-describedby');
      expect(description && document.getElementById(description)?.textContent).toBe(value);
    }
  });
});
