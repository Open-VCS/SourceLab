import { cleanup, fireEvent, render, waitFor } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';

const repository = {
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
};

const issue = {
  id: '33333333-3333-4333-8333-333333333333',
  repository_id: repository.id,
  title: 'Document dashboard behavior',
  body: 'Add component coverage for the dashboard.',
  state: 'open',
  author_id: '44444444-4444-4444-8444-444444444444',
  created_at: '2026-07-24T12:00:00Z',
  updated_at: '2026-07-24T12:00:00Z',
};

const pullRequest = {
  id: '55555555-5555-4555-8555-555555555555',
  repository_id: repository.id,
  title: 'Add dashboard tests',
  description: 'Cover the authenticated dashboard.',
  state: 'open',
  author_id: '44444444-4444-4444-8444-444444444444',
  source_branch: 'tests/dashboard',
  target_branch: 'main',
  created_at: '2026-07-24T12:00:00Z',
  updated_at: '2026-07-24T12:00:00Z',
};

const readiness = {
  status: 'healthy',
  version: '0.4.2',
  components: [{ name: 'database', status: 'ready', message: 'backend=sqlite' }],
};

type AuthStatus = 'loading' | 'authenticated' | 'anonymous';

interface AuthStateFixture {
  readonly status: AuthStatus;
  readonly isAuthenticated: boolean;
  readonly isLoading: boolean;
  readonly user: { readonly username: string } | null;
}

interface DashboardFixture {
  readonly authState: AuthStateFixture;
  readonly repos?: () => Promise<readonly (typeof repository)[]>;
  readonly issues?: () => Promise<readonly (typeof issue)[]>;
  readonly pulls?: () => Promise<readonly (typeof pullRequest)[]>;
  readonly readiness?: () => Promise<typeof readiness>;
}

const authenticated = (username = 'alice'): AuthStateFixture => ({
  status: 'authenticated',
  isAuthenticated: true,
  isLoading: false,
  user: { username },
});

let currentFixture: DashboardFixture = {
  authState: {
    status: 'loading',
    isAuthenticated: false,
    isLoading: true,
    user: null,
  },
};

const goto = vi.fn(() => Promise.resolve());
const fetchUserRepos = vi.fn(
  () => currentFixture.repos?.() ?? Promise.resolve([]),
);
const fetchUserIssues = vi.fn(
  () => currentFixture.issues?.() ?? Promise.resolve([]),
);
const fetchUserPulls = vi.fn(
  () => currentFixture.pulls?.() ?? Promise.resolve([]),
);
const fetchReadiness = vi.fn(
  () => currentFixture.readiness?.() ?? Promise.resolve(readiness),
);

vi.doMock('$app/navigation', () => ({ goto }));
vi.doMock('$app/paths', () => ({ base: '', resolve: (path: string) => path }));
vi.doMock('$app/state', () => ({ navigating: null }));
vi.doMock('$lib/auth.svelte', () => ({
  authState: {
    get status() {
      return currentFixture.authState.status;
    },
    get isAuthenticated() {
      return currentFixture.authState.isAuthenticated;
    },
    get isLoading() {
      return currentFixture.authState.isLoading;
    },
    get user() {
      return currentFixture.authState.user;
    },
  },
  initialiseAuth: vi.fn(),
}));
vi.doMock('$lib/api/repos', () => ({ fetchUserRepos }));
vi.doMock('$lib/api/issues', () => ({ fetchUserIssues }));
vi.doMock('$lib/api/pulls', () => ({ fetchUserPulls }));
vi.doMock('$lib/api/client', () => ({ fetchReadiness }));

const dashboardImport = import('../src/routes/dashboard/+page.svelte');

const importDashboard = async (fixture: DashboardFixture) => {
  currentFixture = fixture;
  goto.mockClear();
  fetchUserRepos.mockClear();
  fetchUserIssues.mockClear();
  fetchUserPulls.mockClear();
  fetchReadiness.mockClear();
  const { default: DashboardPage } = await dashboardImport;
  return { DashboardPage };
};

const renderPopulated = async (
  fixture: Partial<DashboardFixture> = {},
  readyText = 'SourceLab 0.4.2 reports a healthy service.',
) => {
  const { DashboardPage } = await importDashboard({
    authState: authenticated(),
    repos: () => Promise.resolve([repository]),
    issues: () => Promise.resolve([issue]),
    pulls: () => Promise.resolve([pullRequest]),
    readiness: () => Promise.resolve(readiness),
    ...fixture,
  });
  const view = render(DashboardPage);
  await waitFor(() => expect(view.getByText(readyText)).toBeTruthy());
  return view;
};

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.doUnmock('$app/navigation');
  vi.doUnmock('$app/paths');
  vi.doUnmock('$app/state');
  vi.doUnmock('$lib/auth.svelte');
  vi.doUnmock('$lib/api/repos');
  vi.doUnmock('$lib/api/issues');
  vi.doUnmock('$lib/api/pulls');
  vi.doUnmock('$lib/api/client');
});

describe('dashboard page', () => {
  it('shows a loading indicator while authentication is loading', async () => {
    const { DashboardPage } = await importDashboard({
      authState: {
        status: 'loading',
        isAuthenticated: false,
        isLoading: true,
        user: null,
      },
    });

    const view = render(DashboardPage);

    expect(view.getByText('Loading your dashboard…')).toBeTruthy();
    expect(fetchUserRepos).not.toHaveBeenCalled();
    expect(fetchUserIssues).not.toHaveBeenCalled();
    expect(fetchUserPulls).not.toHaveBeenCalled();
    expect(fetchReadiness).not.toHaveBeenCalled();
  });

  it('redirects anonymous users to sign-in', async () => {
    const { DashboardPage } = await importDashboard({
      authState: {
        status: 'anonymous',
        isAuthenticated: false,
        isLoading: false,
        user: null,
      },
    });

    render(DashboardPage);

    await waitFor(() =>
      expect(goto).toHaveBeenCalledWith('/sign-in', { replaceState: true }),
    );
  });

  it('renders live repositories, issues, pull requests, and readiness diagnostics', async () => {
    const view = await renderPopulated();

    expect(fetchUserRepos).toHaveBeenCalledOnce();
    expect(fetchUserIssues).toHaveBeenCalledOnce();
    expect(fetchUserPulls).toHaveBeenCalledOnce();
    expect(fetchReadiness).toHaveBeenCalledOnce();

    expect(
      view.getByRole('complementary', { name: 'Personal navigation' }),
    ).toBeTruthy();
    expect(view.getByRole('heading', { name: 'alice' })).toBeTruthy();
    expect(
      await view.findByRole('heading', { name: 'Document dashboard behavior' }),
    ).toBeTruthy();
    const pullLink = await view.findByRole('link', {
      name: 'Add dashboard tests',
    });
    expect(pullLink.getAttribute('href')).toBe('/alice/source-lab');
    expect(
      (await view.findByRole('link', { name: 'Document dashboard behavior' })).getAttribute(
        'href',
      ),
    ).toBe('/alice/source-lab');
    const repositoryLinks = await view.findAllByRole('link', {
      name: /source-lab/i,
    });
    expect(
      repositoryLinks.some(
        (link) => link.getAttribute('href') === '/alice/source-lab',
      ),
    ).toBe(true);

    const repositoryStat = view
      .getAllByText('Repositories')
      .map((element) => element.closest('.stat-card'))
      .find((element) => element !== null);
    expect(repositoryStat?.textContent).toContain('1');
    expect(repositoryStat?.textContent).toContain('0 public');
    expect(repositoryStat?.textContent).toContain('1 private');

    const issueStat = view.getByText('Open issues').closest('.stat-card');
    expect(issueStat?.textContent).toContain('1');
    const pullStat = view.getByText('Open pull requests').closest('.stat-card');
    expect(pullStat?.textContent).toContain('1');

    expect(
      view.getByText('SourceLab 0.4.2 reports a healthy service.'),
    ).toBeTruthy();
    expect(view.getByText('database')).toBeTruthy();
    expect(view.getByText('Ready')).toBeTruthy();

    expect(view.queryByText('Latest from our changelog')).toBeNull();
    expect(view.queryByText('A clearer forge shell')).toBeNull();
  });

  it('opens the matching repository from the dashboard prompt', async () => {
    const view = await renderPopulated();
    await view.findAllByRole('link', { name: /source-lab/i });
    const input = view.getByLabelText('Jump to a repository');

    await fireEvent.input(input, { target: { value: 'source-lab' } });
    await fireEvent.submit(view.getByRole('search'));

    await waitFor(() =>
      expect(goto).toHaveBeenCalledWith('/alice/source-lab'),
    );
  });

  it('explains when the prompt does not match a repository', async () => {
    const view = await renderPopulated();
    await view.findAllByRole('link', { name: /source-lab/i });
    const input = view.getByLabelText('Jump to a repository');

    await fireEvent.input(input, { target: { value: 'missing' } });
    await fireEvent.submit(view.getByRole('search'));

    expect(
      await view.findByText('No repository matches “missing”. Try another name.'),
    ).toBeTruthy();
    expect(goto).not.toHaveBeenCalledWith(
      expect.stringContaining('/alice/'),
      expect.anything(),
    );
  });

  it('focuses the prompt with the documented keyboard shortcut', async () => {
    const view = await renderPopulated();
    const input = view.getByLabelText('Jump to a repository');

    await fireEvent.keyDown(window, { key: 'k', metaKey: true });

    expect(document.activeElement).toBe(input);
  });

  it('links quick actions to real destinations', async () => {
    const view = await renderPopulated();

    expect(
      view.getByRole('link', { name: 'New repository' }).getAttribute('href'),
    ).toBe('/repositories/new');
    expect(
      view.getByRole('link', { name: 'Your repositories' }).getAttribute('href'),
    ).toBe('/explore');
    const accountLinks = view.getAllByRole('link', {
      name: 'Account settings',
    });
    expect(accountLinks).toHaveLength(2);
    expect(
      accountLinks.every(
        (link) => link.getAttribute('href') === '/@me/preferences',
      ),
    ).toBe(true);
  });

  it('retries a failed pull request request and then renders the results', async () => {
    const pulls = vi
      .fn()
      .mockRejectedValueOnce(new Error('Pull request request failed'))
      .mockResolvedValue([pullRequest]);
    const view = await renderPopulated({ pulls });
    expect(view.getByText('Pull request request failed')).toBeTruthy();

    await fireEvent.click(
      view.getByRole('button', { name: 'Retry loading pull requests' }),
    );

    expect(
      await view.findByRole('heading', { name: 'Add dashboard tests' }),
    ).toBeTruthy();
    expect(pulls).toHaveBeenCalledTimes(2);
  });

  it('retries a failed platform status request', async () => {
    const readinessRequest = vi
      .fn()
      .mockRejectedValueOnce(new Error('Status request failed'))
      .mockResolvedValue(readiness);
    const view = await renderPopulated(
      { readiness: readinessRequest },
      'Add dashboard tests',
    );
    expect(view.getByText('Status request failed')).toBeTruthy();

    await fireEvent.click(
      view.getByRole('button', { name: 'Retry loading platform status' }),
    );

    expect(
      await view.findByText('SourceLab 0.4.2 reports a healthy service.'),
    ).toBeTruthy();
  });

  it('shows API errors for repositories, issues, and pull requests', async () => {
    const { DashboardPage } = await importDashboard({
      authState: authenticated(),
      repos: () => Promise.reject(new Error('Repository request failed')),
      issues: () => Promise.reject(new Error('Issue request failed')),
      pulls: () => Promise.reject(new Error('Pull request request failed')),
    });

    const view = render(DashboardPage);

    await waitFor(() => expect(view.getAllByRole('alert')).toHaveLength(3));
    expect(view.getByText('Repository request failed')).toBeTruthy();
    expect(view.getByText('Issue request failed')).toBeTruthy();
    expect(view.getByText('Pull request request failed')).toBeTruthy();
    expect(view.getByText('Repository summary unavailable.')).toBeTruthy();
  });

  it('shows empty-state messages and dashes when the workspace has no activity', async () => {
    const { DashboardPage } = await importDashboard({
      authState: authenticated(),
    });

    const view = render(DashboardPage);

    await waitFor(() => expect(view.getByText('No repositories yet.')).toBeTruthy());
    expect(view.getByText('No issues assigned to you yet.')).toBeTruthy();
    expect(
      view.getByText('No pull requests assigned to you yet.'),
    ).toBeTruthy();
    expect(
      view.getByText('You have not created a repository yet.'),
    ).toBeTruthy();
    expect(
      view.getByRole('link', { name: /create your first repository/i }),
    ).toBeTruthy();
  });

  it('shows independent loading states while activity requests are pending', async () => {
    const pending = (): Promise<never> => new Promise(() => undefined);
    const { DashboardPage } = await importDashboard({
      authState: authenticated(),
      repos: pending,
      issues: pending,
      pulls: pending,
      readiness: pending,
    });

    const view = render(DashboardPage);
    expect(await view.findByText('Loading pull requests…')).toBeTruthy();
    expect(view.getByText('Loading issues…')).toBeTruthy();
    expect(view.getByText('Checking platform status…')).toBeTruthy();
  });

  it('uses fallback messages for non-Error API failures', async () => {
    const { DashboardPage } = await importDashboard({
      authState: authenticated('alice'),
      repos: () => Promise.reject('repos offline'),
      issues: () => Promise.reject('issues offline'),
      pulls: () => Promise.reject('pulls offline'),
      readiness: () => Promise.reject('status offline'),
    });

    const view = render(DashboardPage);
    await waitFor(() => expect(view.getAllByRole('alert')).toHaveLength(4));
    expect(view.getByText('Unable to load repositories')).toBeTruthy();
    expect(view.getByText('Unable to load issues')).toBeTruthy();
    expect(view.getByText('Unable to load pull requests')).toBeTruthy();
    expect(view.getByText('Unable to load platform status')).toBeTruthy();
    expect(view.getByRole('heading', { name: /alice!/i })).toBeTruthy();
  });
});
