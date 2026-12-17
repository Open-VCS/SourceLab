import { cleanup, fireEvent, render, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { RequestStatusError } from '../src/lib/api/request';

type Repository = {
  id: string;
  slug: string;
  owner: string;
  visibility: string;
  provisioning_state: string;
  lore_remote_name: string;
  lore_remote_url: string | null;
  created_at: string;
  description: string;
  issues_enabled: boolean;
  pulls_enabled: boolean;
};

const repository = (provisioningState: string): Repository => ({
  id: '00000000-0000-4000-8000-000000000001',
  slug: 'demo-repository',
  owner: 'alice',
  visibility: 'public',
  provisioning_state: provisioningState,
  lore_remote_name: 'demo-repository',
  lore_remote_url: 'https://lore.example/demo-repository',
  created_at: '2026-01-01T00:00:00Z',
  description: 'Repository workbench test',
  issues_enabled: true,
  pulls_enabled: true,
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  vi.unstubAllGlobals();
  vi.doUnmock('$app/navigation');
  vi.doUnmock('$app/state');
  vi.doUnmock('$lib/api/lore');
  vi.doUnmock('$lib/api/work');
  vi.doUnmock('$lib/api/repos');
  vi.doUnmock('$lib/api/settings');
  vi.doUnmock('$lib/auth.svelte');
});

const fetchRepositoryMock = vi.fn();
const fetchHistoryMock = vi.fn();
const fetchReadmeMock = vi.fn();
const fetchTreeMock = vi.fn();
const fetchPermissionsMock = vi.fn();
const goto = vi.fn();
const fetchStar = vi.fn();
const setWorkStar = vi.fn();
const fetchPulls = vi.fn();
let currentUrl = new URL('http://localhost/alice/demo-repository');
type AuthSnapshot = { status: string; isAuthenticated: boolean };
let currentAuthState: AuthSnapshot = {
  status: 'authenticated',
  isAuthenticated: true,
};
let mocksInstalled = false;

const loadPage = async (
  fetchRepositoryByOwnerAndSlug: typeof fetchRepositoryMock,
  fetchHistory: typeof fetchHistoryMock,
  fetchReadme: typeof fetchReadmeMock,
  fetchTree: typeof fetchTreeMock,
  auth: AuthSnapshot = { status: 'authenticated', isAuthenticated: true },
  query = '',
) => {
  currentAuthState = auth;
  currentUrl = new URL(`http://localhost/alice/demo-repository${query}`);
  fetchStar.mockResolvedValue({ starred: false, count: 2 });
  setWorkStar.mockResolvedValue(undefined);
  fetchPulls.mockResolvedValue({ items: [], total: 0, page: 1, per_page: 20, total_pages: 0 });
  fetchRepositoryMock.mockImplementation(fetchRepositoryByOwnerAndSlug);
  fetchHistoryMock.mockImplementation(fetchHistory);
  fetchReadmeMock.mockImplementation(fetchReadme);
  fetchTreeMock.mockImplementation(fetchTree);
  fetchPermissionsMock.mockResolvedValue({
    can_view: true,
    can_write: false,
    can_admin: false,
    archived: false,
    issues_enabled: true,
    pulls_enabled: false,
  });
  if (mocksInstalled) {
    const { default: RepositoryPage } = await import(
      '../src/routes/[username]/[reponame]/+page.svelte'
    );
    const { default: RepositoryRoute } = await import('./fixtures/RepositoryRoute.svelte');
    return render(RepositoryRoute, { props: { Page: RepositoryPage } });
  }

  vi.doMock('$app/navigation', () => ({ goto }));
  vi.doMock('$app/state', () => ({
    page: {
      params: { username: 'alice', reponame: 'demo-repository' },
      get url() {
        return currentUrl;
      },
    },
  }));
  vi.doMock('$lib/auth.svelte', () => ({
    authState: {
      get status() {
        return currentAuthState.status;
      },
      get isAuthenticated() {
        return currentAuthState.isAuthenticated;
      },
    },
    initialiseAuth: vi.fn(),
  }));
  vi.doMock('$lib/api/repos', () => ({
    fetchRepositoryByOwnerAndSlug: fetchRepositoryMock,
  }));
  vi.doMock('$lib/api/settings', () => ({
    fetchRepositoryPermissions: fetchPermissionsMock,
  }));
  vi.doMock('$lib/api/work', () => ({
    setWorkStar,
    recordWorkVisit: vi.fn().mockResolvedValue(undefined),
  }));
  vi.doMock('$lib/api/lore', () => ({
    fetchFile: vi.fn(),
    fetchTree: fetchTreeMock,
    fetchHistory: fetchHistoryMock,
    fetchReadme: fetchReadmeMock,
    fetchRepositoryBranches: vi
      .fn()
      .mockResolvedValue({
        branches: [
          {
            id: 'dev',
            name: 'Dev',
            category: 'work',
            revision: 'abcdef1234567890',
            current: true,
          },
        ],
      }),
    fetchRepositoryStar: fetchStar,
    fetchRepositoryPulls: fetchPulls,
  }));
  mocksInstalled = true;

  const { default: RepositoryPage } = await import(
    '../src/routes/[username]/[reponame]/+page.svelte'
  );
  const { default: RepositoryRoute } = await import('./fixtures/RepositoryRoute.svelte');
  return render(RepositoryRoute, { props: { Page: RepositoryPage } });
};

describe('repository page', () => {
  it('renders public repository content for anonymous visitors without redirecting', async () => {
    const view = await loadPage(
      vi.fn().mockResolvedValue(repository('active')),
      vi.fn().mockResolvedValue({
        entries: [{ revision: 'abcdef1234567890', summary: 'Initial commit' }],
        has_more: false,
        total: 1,
      }),
      vi
        .fn()
        .mockResolvedValue({ content: '# Public readme', path: 'README.md' }),
      vi.fn().mockResolvedValue({
        entries: [{ path: 'README.md', kind: 'file' }],
        revision: 'abcdef1234567890',
      }),
      { status: 'anonymous', isAuthenticated: false },
    );

    expect(
      await view.findByRole('heading', { name: 'Public readme' }),
    ).toBeTruthy();
    expect(view.getByRole('heading', { name: 'demo-repository' })).toBeTruthy();
    expect(goto).not.toHaveBeenCalled();
    expect(fetchPermissionsMock).not.toHaveBeenCalled();

    const nav = view.getByRole('navigation', {
      name: 'Repository navigation',
    });
    expect(within(nav).queryByRole('link', { name: 'Settings' })).toBeNull();
  });

  it('shows a not-found error for an anonymous private repository', async () => {
    const view = await loadPage(
      vi.fn().mockRejectedValue(new Error('repository not found')),
      vi.fn(),
      vi.fn(),
      vi.fn(),
      { status: 'anonymous', isAuthenticated: false },
    );

    expect(
      await view.findByRole('heading', { name: 'Repository not found' }),
    ).toBeTruthy();
    expect(goto).not.toHaveBeenCalled();
  });

  it('shows a loading indicator while repository data is fetched', async () => {
    let resolveRepository: (value: Repository) => void = () => undefined;
    const repositoryRequest = new Promise<Repository>((resolve) => {
      resolveRepository = resolve;
    });

    const view = await loadPage(
      vi.fn(() => repositoryRequest),
      vi.fn(),
      vi.fn(),
      vi.fn(),
    );

    expect(view.getByRole('status').textContent).toContain(
      'Loading repository…',
    );
    resolveRepository(repository('pending'));
    expect(
      await view.findByRole('heading', { name: 'Repository pending' }),
    ).toBeTruthy();
  });

  it('shows the API error when repository loading fails', async () => {
    const view = await loadPage(
      vi.fn().mockRejectedValue(new Error('Repository unavailable')),
      vi.fn(),
      vi.fn(),
      vi.fn(),
    );

    expect((await view.findByRole('alert')).textContent).toContain(
      'Repository unavailable',
    );
    expect(
      view.getByRole('heading', { name: 'Repository not found' }),
    ).toBeTruthy();
  });

  it('renders repository content for an active repository', async () => {
    const view = await loadPage(
      vi.fn().mockResolvedValue(repository('active')),
      vi.fn().mockResolvedValue({
        entries: [{ revision: 'abcdef1234567890', summary: 'Initial commit' }],
        has_more: false,
        total: 12,
      }),
      vi
        .fn()
        .mockResolvedValue({ content: '# Demo repository', path: 'README.md' }),
      vi.fn().mockResolvedValue({
        entries: [{ path: 'README.md', kind: 'file' }],
        revision: 'abcdef1234567890',
      }),
    );

    expect(
      await view.findByRole('heading', { name: 'README.md' }),
    ).toBeTruthy();
    expect(view.getByRole('heading', { name: 'Demo repository' })).toBeTruthy();
    expect(await view.findByRole('button', { name: 'README.md' })).toBeTruthy();
    expect(await view.findByRole('link', { name: 'Activity 12 commits' })).toBeTruthy();
    expect(view.getByText('Initial commit')).toBeTruthy();
    expect(
      view.getByRole('link', { name: 'Activity 12 commits' }).getAttribute('href'),
    ).toBe('/alice/demo-repository/commits');
    expect(view.queryByRole('heading', { name: 'Recent History' })).toBeNull();
  });

  it('renders persistent repository navigation with the code section active', async () => {
    const view = await loadPage(
      vi.fn().mockResolvedValue(repository('active')),
      vi.fn().mockResolvedValue({
        entries: [{ revision: 'abcdef1234567890', summary: 'Initial commit' }],
        has_more: false,
        total: 1,
      }),
      vi
        .fn()
        .mockResolvedValue({ content: '# Demo repository', path: 'README.md' }),
      vi.fn().mockResolvedValue({
        entries: [{ path: 'README.md', kind: 'file' }],
        revision: 'abcdef1234567890',
      }),
    );

    await view.findByRole('heading', { name: 'demo-repository' });

    const nav = view.getByRole('navigation', {
      name: 'Repository navigation',
    });
    expect(
      within(nav)
        .getAllByRole('link')
        .map((link) => link.textContent?.trim()),
    ).toEqual(['Issues', 'Milestones', 'Code', 'Pull requests', 'Branches', 'Commits', 'Compare', 'Wiki']);
    expect(
      within(nav).getByRole('link', { name: 'Code' }).getAttribute('href'),
    ).toBe('/alice/demo-repository');
    expect(
      within(nav).getByRole('link', { name: 'Issues' }).getAttribute('href'),
    ).toBe('/alice/demo-repository/issues');
    expect(
      within(nav).getByRole('link', { name: 'Commits' }).getAttribute('href'),
    ).toBe('/alice/demo-repository/commits');
    expect(
      within(nav).getByRole('link', { name: 'Compare' }).getAttribute('href'),
    ).toBe('/alice/demo-repository/compare');
    expect(
      within(nav).getByRole('link', { name: 'Wiki' }).getAttribute('href'),
    ).toBe('/alice/demo-repository/wiki');
    expect(
      within(nav)
        .getByRole('link', { name: 'Code' })
        .getAttribute('aria-current'),
    ).toBe('page');
    expect(view.getByRole('link', { name: 'alice' }).getAttribute('href')).toBe(
      '/explore?owner=alice',
    );
    expect(
      within(view.getByRole('navigation', { name: 'Breadcrumb' }))
        .getByRole('link', { name: 'demo-repository' })
        .getAttribute('href'),
    ).toBe('/alice/demo-repository');
    expect(
      within(nav)
        .getByRole('link', { name: 'Pull requests' })
        .getAttribute('href'),
    ).toBe('/alice/demo-repository?view=pulls');
    expect(view.queryByText('Unavailable')).toBeNull();
  });

  it('shows a provisioning message for a pending repository', async () => {
    const view = await loadPage(
      vi.fn().mockResolvedValue(repository('pending')),
      vi.fn(),
      vi.fn(),
      vi.fn(),
    );

    expect(
      await view.findByRole('heading', { name: 'Repository pending' }),
    ).toBeTruthy();
    expect(
      view.getByText(
        'Lore content will be available after repository setup is active.',
      ),
    ).toBeTruthy();
  });

  it('shows a provisioning failure message for a failed repository', async () => {
    const view = await loadPage(
      vi.fn().mockResolvedValue(repository('failed')),
      vi.fn(),
      vi.fn(),
      vi.fn(),
    );

    expect(
      await view.findByRole('heading', { name: 'Repository unavailable' }),
    ).toBeTruthy();
    expect(
      view.getByText(
        'Lore content is unavailable because repository provisioning failed.',
      ),
    ).toBeTruthy();
  });

  it('warns when history fails but README succeeds', async () => {
    const view = await loadPage(
      vi.fn().mockResolvedValue(repository('active')),
      vi.fn().mockRejectedValue(new Error('history unavailable')),
      vi.fn().mockResolvedValue({ content: '# Readme', path: 'README.md' }),
      vi.fn().mockResolvedValue({ entries: [], revision: 'revision-1' }),
    );

    expect((await view.findByRole('alert')).textContent).toContain(
      'Repository history could not be loaded.',
    );
    expect(view.getByRole('heading', { name: 'Readme' })).toBeTruthy();
  });

  it('suppresses expected README absence but warns for other README errors', async () => {
    const expectedAbsence = await loadPage(
      vi.fn().mockResolvedValue(repository('active')),
      vi.fn().mockResolvedValue({
        entries: [{ revision: 'abcdef1234567890', summary: 'Initial revision' }],
      }),
      vi.fn().mockRejectedValue(new RequestStatusError('No documentation', 404)),
      vi.fn().mockResolvedValue({ entries: [], revision: 'revision-1' }),
    );
    await expectedAbsence.findByText('Initial revision', { exact: true });
    expect(expectedAbsence.queryByRole('alert')).toBeNull();

    for (const error of [
      new Error('README not found'),
      new RequestStatusError('README not found upstream', 503),
    ]) {
      cleanup();
      const unexpected = await loadPage(
        vi.fn().mockResolvedValue(repository('active')),
        vi.fn().mockResolvedValue({ entries: [], revision: 'revision-1' }),
        vi.fn().mockRejectedValue(error),
        vi.fn().mockResolvedValue({ entries: [], revision: 'revision-1' }),
      );
      expect((await unexpected.findByRole('alert')).textContent).toContain(
        'README could not be loaded.',
      );
    }
  });
  it('uses an actual branch revision for both history and README', async () => {
    const history = vi.fn().mockResolvedValue({ entries: [], total: 0 });
    const readme = vi
      .fn()
      .mockResolvedValue({ path: 'docs/README.md', content: '# Branch notes' });
    const tree = vi
      .fn()
      .mockResolvedValue({ entries: [], revision: 'abcdef1234567890' });
    const view = await loadPage(
      vi.fn().mockResolvedValue(repository('active')),
      history,
      readme,
      tree,
      { status: 'authenticated', isAuthenticated: true },
      '?branch=dev&revision=abcdef1234567890',
    );

    expect(
      await view.findByRole('heading', { name: 'Branch notes' }),
    ).toBeTruthy();
    expect(history).toHaveBeenCalledWith(
      repository('active').id,
      20,
      'abcdef1234567890',
    );
    expect(readme).toHaveBeenCalledWith(
      repository('active').id,
      'abcdef1234567890',
    );
    expect(tree).toHaveBeenCalledWith(
      repository('active').id,
      undefined,
      'abcdef1234567890',
    );
    expect(
      view
        .getByRole('link', { name: 'Open docs/README.md' })
        .getAttribute('href'),
    ).toContain('revision=abcdef1234567890');
  });

  it('saves the star and displays the confirmed count', async () => {
    const view = await loadPage(
      vi.fn().mockResolvedValue(repository('active')),
      vi.fn().mockResolvedValue({ entries: [], total: 0 }),
      vi.fn().mockRejectedValue(new Error('not found')),
      vi.fn().mockResolvedValue({ entries: [], revision: 'revision-1' }),
    );
    const button = await view.findByRole('button', { name: 'Star repository' });
    fetchStar.mockResolvedValue({ starred: true, count: 3 });
    await fireEvent.click(button);
    expect(setWorkStar).toHaveBeenCalledWith(repository('active').id, true);
    const starred = await view.findByRole('button', {
      name: 'Unstar repository',
    });
    expect(starred.textContent).toContain('3');
    expect(starred.getAttribute('aria-pressed')).toBe('true');
  });

  it('loads pull requests for the current repository instead of the code', async () => {
    const history = vi.fn();
    const view = await loadPage(
      vi.fn().mockResolvedValue(repository('active')),
      history,
      vi.fn(),
      vi.fn(),
      { status: 'authenticated', isAuthenticated: true },
      '?view=pulls',
    );
    expect(
      await view.findByText('No open pull requests.'),
    ).toBeTruthy();
    expect(fetchPulls).toHaveBeenCalledWith(repository('active').id, { page: 1, state: 'open', q: '' }, expect.any(AbortSignal));
    expect(history).not.toHaveBeenCalled();
    expect(
      view
        .getByRole('link', { name: 'Pull requests' })
        .getAttribute('aria-current'),
    ).toBe('page');
  });
});
