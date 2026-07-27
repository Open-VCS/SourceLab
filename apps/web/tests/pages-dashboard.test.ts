import { render, waitFor } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';

const repository = {
  id: '11111111-1111-4111-8111-111111111111',
  project_id: '22222222-2222-4222-8222-222222222222',
  owner: 'alice',
  slug: 'source-lab',
  visibility: 'private',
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
}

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

const dashboardImport = import('../src/routes/dashboard/+page.svelte');

const importDashboard = async (fixture: DashboardFixture) => {
  currentFixture = fixture;
  goto.mockClear();
  fetchUserRepos.mockClear();
  fetchUserIssues.mockClear();
  fetchUserPulls.mockClear();
  const { default: DashboardPage } = await dashboardImport;
  return { DashboardPage };
};

afterEach(() => {
  vi.unstubAllGlobals();
  vi.doUnmock('$app/navigation');
  vi.doUnmock('$app/paths');
  vi.doUnmock('$app/state');
  vi.doUnmock('$lib/auth.svelte');
  vi.doUnmock('$lib/api/repos');
  vi.doUnmock('$lib/api/issues');
  vi.doUnmock('$lib/api/pulls');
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

  it('renders authenticated repositories, issues, pulls, and the sidebar', async () => {
    const { DashboardPage } = await importDashboard({
      authState: {
        status: 'authenticated',
        isAuthenticated: true,
        isLoading: false,
        user: { username: 'alice' },
      },
      repos: () => Promise.resolve([repository]),
      issues: () => Promise.resolve([issue]),
      pulls: () => Promise.resolve([pullRequest]),
    });

    const view = render(DashboardPage);

    await waitFor(() =>
      expect(
        view.getByRole('heading', { name: 'Add dashboard tests' }),
      ).toBeTruthy(),
    );
    expect(fetchUserRepos).toHaveBeenCalledOnce();
    expect(fetchUserIssues).toHaveBeenCalledOnce();
    expect(fetchUserPulls).toHaveBeenCalledOnce();
    expect(
      view.getByRole('complementary', { name: 'Personal navigation' }),
    ).toBeTruthy();
    expect(view.getByRole('heading', { name: 'alice' })).toBeTruthy();
    expect(
      view.getByRole('heading', { name: 'Document dashboard behavior' }),
    ).toBeTruthy();
    expect(
      view.getByRole('heading', { name: 'Add dashboard tests' }),
    ).toBeTruthy();
    expect(
      view.getByRole('link', { name: /source-lab/i }).getAttribute('href'),
    ).toBe('/alice/source-lab');
  });

  it('shows API errors for repositories, issues, and pull requests', async () => {
    const { DashboardPage } = await importDashboard({
      authState: {
        status: 'authenticated',
        isAuthenticated: true,
        isLoading: false,
        user: { username: 'alice' },
      },
      repos: () => Promise.reject(new Error('Repository request failed')),
      issues: () => Promise.reject(new Error('Issue request failed')),
      pulls: () => Promise.reject(new Error('Pull request request failed')),
    });

    const view = render(DashboardPage);

    await waitFor(() => expect(view.getAllByRole('alert')).toHaveLength(3));
    expect(view.getByText('Repository request failed')).toBeTruthy();
    expect(view.getByText('Issue request failed')).toBeTruthy();
    expect(view.getByText('Pull request request failed')).toBeTruthy();
  });

  it('shows empty-state messages when the authenticated user has no activity', async () => {
    const { DashboardPage } = await importDashboard({
      authState: {
        status: 'authenticated',
        isAuthenticated: true,
        isLoading: false,
        user: { username: 'alice' },
      },
    });

    const view = render(DashboardPage);

    await waitFor(() =>
      expect(view.getByText('No repositories yet.')).toBeTruthy(),
    );
    expect(view.getByText('No issues assigned to you yet.')).toBeTruthy();
    expect(
      view.getByText('No pull requests assigned to you yet.'),
    ).toBeTruthy();
  });

  it('shows independent loading states while activity requests are pending', async () => {
    const pending = (): Promise<never> => new Promise(() => undefined);
    const { DashboardPage } = await importDashboard({
      authState: {
        status: 'authenticated',
        isAuthenticated: true,
        isLoading: false,
        user: { username: 'alice' },
      },
      repos: pending,
      issues: pending,
      pulls: pending,
    });

    const view = render(DashboardPage);
    expect(await view.findByText('Loading pull requests…')).toBeTruthy();
    expect(view.getByText('Loading issues…')).toBeTruthy();
  });

  it('uses fallback messages for non-Error API failures', async () => {
    const { DashboardPage } = await importDashboard({
      authState: {
        status: 'authenticated',
        isAuthenticated: true,
        isLoading: false,
        user: null,
      },
      repos: () => Promise.reject('repos offline'),
      issues: () => Promise.reject('issues offline'),
      pulls: () => Promise.reject('pulls offline'),
    });

    const view = render(DashboardPage);
    await waitFor(() => expect(view.getAllByRole('alert')).toHaveLength(3));
    expect(view.getByText('Unable to load repositories')).toBeTruthy();
    expect(view.getByText('Unable to load issues')).toBeTruthy();
    expect(view.getByText('Unable to load pull requests')).toBeTruthy();
    expect(view.getByRole('heading', { name: /there!/i })).toBeTruthy();
  });
});
