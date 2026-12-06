import { cleanup, render, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';

type Repository = {
  id: string;
  slug: string;
  owner: string;
  visibility: string;
  provisioning_state: string;
  lore_remote_name: string;
  lore_remote_url: string | null;
  created_at: string;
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
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  vi.unstubAllGlobals();
  vi.doUnmock('$app/navigation');
  vi.doUnmock('$app/state');
  vi.doUnmock('$lib/api/lore');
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
type AuthSnapshot = { status: string; isAuthenticated: boolean };
let currentAuthState: AuthSnapshot = {
  status: 'authenticated',
  isAuthenticated: true,
};
let mocksInstalled = false;

const loadPage = async (
  fetchRepositoryByOwnerAndSlug: ReturnType<typeof vi.fn>,
  fetchHistory: ReturnType<typeof vi.fn>,
  fetchReadme: ReturnType<typeof vi.fn>,
  fetchTree: ReturnType<typeof vi.fn>,
  auth: AuthSnapshot = { status: 'authenticated', isAuthenticated: true },
) => {
  currentAuthState = auth;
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
    return render(RepositoryPage);
  }

  vi.doMock('$app/navigation', () => ({ goto }));
  vi.doMock('$app/state', () => ({
    page: {
      params: { username: 'alice', reponame: 'demo-repository' },
      url: new URL('http://localhost/alice/demo-repository'),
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
  vi.doMock('$lib/api/lore', () => ({
    fetchFile: vi.fn(),
    fetchTree: fetchTreeMock,
    fetchHistory: fetchHistoryMock,
    fetchReadme: fetchReadmeMock,
  }));
  mocksInstalled = true;

  const { default: RepositoryPage } = await import(
    '../src/routes/[username]/[reponame]/+page.svelte'
  );
  return render(RepositoryPage);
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
      vi.fn().mockResolvedValue({ content: '# Public readme', path: 'README.md' }),
      vi.fn().mockResolvedValue({
        entries: [{ path: 'README.md', kind: 'file' }],
        revision: 'abcdef1234567890',
      }),
      { status: 'anonymous', isAuthenticated: false },
    );

    expect(await view.findByRole('heading', { name: 'Public readme' })).toBeTruthy();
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

    expect(await view.findByRole('heading', { name: 'Repository not found' })).toBeTruthy();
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
    resolveRepository(repository('active'));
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

    expect(await view.findByRole('heading', { name: 'README' })).toBeTruthy();
    expect(view.getByRole('heading', { name: 'Demo repository' })).toBeTruthy();
    expect(await view.findByText('README.md')).toBeTruthy();
    expect(await view.findByText('12 commits')).toBeTruthy();
    expect(view.getByText('Initial commit')).toBeTruthy();
    expect(
      view.getByRole('link', { name: '12 commits' }).getAttribute('href'),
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
      vi.fn().mockResolvedValue({ content: '# Demo repository', path: 'README.md' }),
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
    ).toEqual(['Code', 'Issues', 'Commits', 'Compare']);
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
      within(nav).getByRole('link', { name: 'Code' }).getAttribute('aria-current'),
    ).toBe('page');
    expect(
      view.getByRole('link', { name: 'alice' }).getAttribute('href'),
    ).toBe('/explore?owner=alice');
    expect(
      view.getByRole('link', { name: 'demo-repository' }).getAttribute('href'),
    ).toBe('/alice/demo-repository');
    expect(view.queryByText('Pull requests')).toBeNull();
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
      view.getByText('Repository is waiting for setup to finish.'),
    ).toBeTruthy();
    expect(view.getByText('Provisioning pending')).toBeTruthy();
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
    expect(view.getByText('Provisioning failed')).toBeTruthy();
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
      vi.fn().mockResolvedValue({ entries: [], revision: 'revision-1' }),
      vi.fn().mockRejectedValue(new Error('README 404 not found')),
      vi.fn().mockResolvedValue({ entries: [], revision: 'revision-1' }),
    );
    await expectedAbsence.findByRole('heading', { name: 'demo-repository' });
    expect(expectedAbsence.queryByRole('alert')).toBeNull();

    cleanup();
    const unexpected = await loadPage(
      vi.fn().mockResolvedValue(repository('active')),
      vi.fn().mockResolvedValue({ entries: [], revision: 'revision-1' }),
      vi.fn().mockRejectedValue(new Error('README server unavailable')),
      vi.fn().mockResolvedValue({ entries: [], revision: 'revision-1' }),
    );
    expect((await unexpected.findByRole('alert')).textContent).toContain(
      'README could not be loaded.',
    );
  });
});
